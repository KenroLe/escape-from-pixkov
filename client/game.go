package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/color"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/ebitenutil"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// pixels per world unit
const worldScale = 1.0

// sprite scale factors
const (
	vestScale   = 4.0
	helmetScale = 4.0
	gunScale    = 3.5
)

var (
	colBg     = color.RGBA{0x14, 0x20, 0x14, 0xff}
	colGrid   = color.RGBA{0x20, 0x30, 0x20, 0xff}
	colBorder = color.RGBA{0x88, 0x88, 0x88, 0xff}
	colHPFull = color.RGBA{0x00, 0xdd, 0x44, 0xff}
	colHPMid  = color.RGBA{0xff, 0xaa, 0x00, 0xff}
	colHPLow  = color.RGBA{0xff, 0x22, 0x22, 0xff}
	colHPBg   = color.RGBA{0x44, 0x00, 0x00, 0xff}
	colWaitBg = color.RGBA{0x0c, 0x10, 0x1c, 0xff}
)

// ── App phase ─────────────────────────────────────────────────────────────────

type AppPhase int

const (
	AppLogin    AppPhase = iota // Login screen
	AppRegister                 // Register screen
	AppMenu
	AppStash // pre-raid stash management
	AppGame  // connected to server
)

// ── Drag-and-drop state ───────────────────────────────────────────────────────

type DragState struct {
	Active  bool
	ItemID  string
	Rotated bool   // current drag rotation (R to toggle)
	Source  string // "stash" | "backpack" | "equip"
	SrcRow  int    // original grid row (stash/backpack)
	SrcCol  int    // original grid col (stash/backpack)
	SrcRot  bool   // original rotation (for return)
	SrcSlot int    // equipment slot index (equip only)
}

// ── Game ──────────────────────────────────────────────────────────────────────

type Game struct {
	conn             *websocket.Conn
	wsMu             sync.Mutex
	state            *State
	inv              Inventory
	stash            Grid
	appPhase         AppPhase
	drag             DragState
	dragX, dragY     int
	invOpen          bool
	hoveredBPSlot    int // backpack slot under cursor (-1=none)
	hoveredStashSlot int // stash grid slot (-1=none)
	hovStashEqSlot   int // equipment slot in stash screen (-1=none)
	activeGun        int // 0=gun1, 1=gun2
	inputTick        int
	screenW          int
	screenH          int
	serverURL        string
	playerName       string
	connectErr       string

	// Auth state
	authMu               sync.Mutex
	usernameInput        string
	passwordInput        string
	confirmPasswordInput string
	activeInput          int // 0 = username, 1 = password, 2 = confirm password
	authError            string
	authLoading          bool
	sessionToken         string

	// Temporary inventory
	inbox          []string
	stashFetchTick int

	// Visual rays
	visualRays []VisualRay
	raysMu     sync.Mutex

	// Animation states for players
	animStates map[string]*PlayerAnimState
	animMu     sync.Mutex
}

type VisualRay struct {
	StartX, StartY float64
	EndX, EndY     float64
	Age            int
}

type PlayerAnimState struct {
	LastX, LastY float64
	WalkPhase    float64
	CurrentRot   float64
	RecoilDist   float64
	RecoilAngle  float64
}

func (g *Game) sendMsg(typ string, payload any) {
	data, _ := json.Marshal(map[string]any{"type": typ, "payload": payload})
	g.wsMu.Lock()
	defer g.wsMu.Unlock()
	if g.conn != nil {
		g.conn.WriteMessage(websocket.TextMessage, data)
	}
}

func (g *Game) readLoop() {
	for {
		_, data, err := g.conn.ReadMessage()
		if err != nil {
			g.state.mu.Lock()
			g.state.errMsg = "Disconnected: " + err.Error()
			g.state.mu.Unlock()
			return
		}
		var env Envelope
		if json.Unmarshal(data, &env) != nil {
			continue
		}
		g.state.handle(env)

		switch env.Type {
		case MsgLobbyJoined:
			// Push local equipment to the server so it reflects our loadout.
			g.syncEquipmentToServer()
		case MsgItemGive:
			var p ItemGivePayload
			if json.Unmarshal(env.Payload, &p) == nil && p.ItemID != "" {
				g.inbox = append(g.inbox, p.ItemID)
				g.saveStash()
			}
		case MsgGameShot:
			var p ShotPayload
			if json.Unmarshal(env.Payload, &p) == nil {
				g.raysMu.Lock()
				g.visualRays = append(g.visualRays, VisualRay{
					StartX: p.StartX,
					StartY: p.StartY,
					EndX:   p.EndX,
					EndY:   p.EndY,
					Age:    8,
				})
				g.raysMu.Unlock()

				g.animMu.Lock()
				if g.animStates == nil {
					g.animStates = make(map[string]*PlayerAnimState)
				}
				state, exists := g.animStates[p.OwnerID]
				if !exists {
					state = &PlayerAnimState{}
					g.animStates[p.OwnerID] = state
				}
				state.RecoilDist = 10.0  // Peak kickback distance
				state.RecoilAngle = 0.20 // Peak barrel tilt (radians)
				g.animMu.Unlock()
			}
		}
	}
}

// connect dials the server, sends join, and starts the read loop.
func (g *Game) connect() error {
	g.authMu.Lock()
	token := g.sessionToken
	g.authMu.Unlock()

	urlWithToken := g.serverURL
	if token != "" {
		if strings.Contains(urlWithToken, "?") {
			urlWithToken += "&token=" + token
		} else {
			urlWithToken += "?token=" + token
		}
	}

	conn, _, err := websocket.DefaultDialer.Dial(urlWithToken, nil)
	if err != nil {
		return err
	}
	g.state = newState()
	g.wsMu.Lock()
	g.conn = conn
	g.wsMu.Unlock()
	g.sendMsg(MsgJoin, JoinPayload{Name: g.playerName})
	go g.readLoop()
	return nil
}

// syncEquipmentToServer sends the local inventory equipment to the server.
func (g *Game) syncEquipmentToServer() {
	for i, itemID := range g.inv.Equipped {
		g.sendMsg(MsgEquip, EquipPayload{Slot: equippedSlots[i], ItemID: itemID})
	}
}

// ── Drag-and-drop helpers ─────────────────────────────────────────────────────

// returnDragToSource puts the dragged item back at its original position.
func (g *Game) returnDragToSource() {
	switch g.drag.Source {
	case "stash":
		g.stash.Place(g.drag.ItemID, g.drag.SrcRow, g.drag.SrcCol, g.drag.SrcRot)
	case "backpack":
		g.inv.Backpack.Place(g.drag.ItemID, g.drag.SrcRow, g.drag.SrcCol, g.drag.SrcRot)
	case "equip":
		g.inv.Equipped[g.drag.SrcSlot] = g.drag.ItemID
	case "inbox":
		g.inbox = append(g.inbox, "")
		copy(g.inbox[g.drag.SrcSlot+1:], g.inbox[g.drag.SrcSlot:])
		g.inbox[g.drag.SrcSlot] = g.drag.ItemID
	}
}

// ── ebiten.Game ───────────────────────────────────────────────────────────────

func (g *Game) Layout(outsideW, outsideH int) (int, int) {
	g.screenW = outsideW
	g.screenH = outsideH
	return outsideW, outsideH
}

func (g *Game) Update() error {
	sw := float64(g.screenW)
	sh := float64(g.screenH)

	// Tick visual rays
	g.raysMu.Lock()
	activeRays := make([]VisualRay, 0, len(g.visualRays))
	for _, r := range g.visualRays {
		r.Age--
		if r.Age > 0 {
			activeRays = append(activeRays, r)
		}
	}
	g.visualRays = activeRays
	g.raysMu.Unlock()

	if ebiten.IsKeyPressed(ebiten.KeyEscape) {
		switch g.appPhase {
		case AppLogin:
			return ebiten.Termination
		case AppRegister:
			g.authMu.Lock()
			g.authError = ""
			g.authMu.Unlock()
			g.passwordInput = ""
			g.confirmPasswordInput = ""
			g.activeInput = 0
			g.appPhase = AppLogin
			return nil
		case AppStash:
			g.appPhase = AppMenu
			return nil
		case AppMenu:
			g.authMu.Lock()
			g.sessionToken = ""
			g.authMu.Unlock()
			g.appPhase = AppLogin
			return nil
		default:
			return ebiten.Termination
		}
	}

	if g.appPhase == AppStash {
		g.stashFetchTick++
		if g.stashFetchTick >= 180 {
			g.stashFetchTick = 0
			if !g.drag.Active {
				g.fetchStash()
			}
		}
	}

	switch g.appPhase {
	case AppLogin:
		return g.updateLogin(sw, sh)
	case AppRegister:
		return g.updateRegister(sw, sh)
	case AppMenu:
		return g.updateMenu(sw, sh)
	case AppStash:
		return g.updateStash(sw, sh)
	case AppGame:
		return g.updateGame(sw, sh)
	}
	return nil
}

func (g *Game) updateLogin(sw, sh float64) error {
	g.authMu.Lock()
	loading := g.authLoading
	g.authMu.Unlock()

	if loading {
		return nil
	}

	// 1. Text input capturing
	var run []rune
	run = ebiten.AppendInputChars(run)
	for _, r := range run {
		if g.activeInput == 0 {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
				if len(g.usernameInput) < 20 {
					g.usernameInput += string(r)
				}
			}
		} else {
			if r >= 32 && r <= 126 {
				if len(g.passwordInput) < 72 {
					g.passwordInput += string(r)
				}
			}
		}
	}

	// 2. Backspace
	if inpututil.IsKeyJustPressed(ebiten.KeyBackspace) {
		if g.activeInput == 0 {
			if len(g.usernameInput) > 0 {
				g.usernameInput = g.usernameInput[:len(g.usernameInput)-1]
			}
		} else {
			if len(g.passwordInput) > 0 {
				g.passwordInput = g.passwordInput[:len(g.passwordInput)-1]
			}
		}
	}

	// 3. Tab to switch fields
	if inpututil.IsKeyJustPressed(ebiten.KeyTab) {
		g.activeInput = (g.activeInput + 1) % 2
	}

	// 4. Enter to submit (defaults to Login)
	if inpututil.IsKeyJustPressed(ebiten.KeyEnter) {
		if g.usernameInput != "" && g.passwordInput != "" {
			g.performAuth("/login")
		}
	}

	// 5. Mouse clicks
	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
		mx, my := ebiten.CursorPosition()
		if idx := inputFieldClicked(sw, sh, mx, my); idx >= 0 {
			g.activeInput = idx
		} else {
			switch loginButtonClicked(sw, sh, mx, my) {
			case 0: // LOGIN
				if g.usernameInput != "" && g.passwordInput != "" {
					g.performAuth("/login")
				}
			case 1: // REGISTER (Transition to AppRegister screen)
				g.authMu.Lock()
				g.authError = ""
				g.authMu.Unlock()
				g.passwordInput = ""
				g.confirmPasswordInput = ""
				g.activeInput = 1
				g.appPhase = AppRegister
			}
		}
	}

	return nil
}

func (g *Game) updateRegister(sw, sh float64) error {
	g.authMu.Lock()
	loading := g.authLoading
	g.authMu.Unlock()

	if loading {
		return nil
	}

	// 1. Text input capturing
	var run []rune
	run = ebiten.AppendInputChars(run)
	for _, r := range run {
		if g.activeInput == 0 {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
				if len(g.usernameInput) < 20 {
					g.usernameInput += string(r)
				}
			}
		} else if g.activeInput == 1 {
			if r >= 32 && r <= 126 {
				if len(g.passwordInput) < 72 {
					g.passwordInput += string(r)
				}
			}
		} else if g.activeInput == 2 {
			if r >= 32 && r <= 126 {
				if len(g.confirmPasswordInput) < 72 {
					g.confirmPasswordInput += string(r)
				}
			}
		}
	}

	// 2. Backspace
	if inpututil.IsKeyJustPressed(ebiten.KeyBackspace) {
		if g.activeInput == 0 {
			if len(g.usernameInput) > 0 {
				g.usernameInput = g.usernameInput[:len(g.usernameInput)-1]
			}
		} else if g.activeInput == 1 {
			if len(g.passwordInput) > 0 {
				g.passwordInput = g.passwordInput[:len(g.passwordInput)-1]
			}
		} else if g.activeInput == 2 {
			if len(g.confirmPasswordInput) > 0 {
				g.confirmPasswordInput = g.confirmPasswordInput[:len(g.confirmPasswordInput)-1]
			}
		}
	}

	// 3. Tab to switch fields
	if inpututil.IsKeyJustPressed(ebiten.KeyTab) {
		g.activeInput = (g.activeInput + 1) % 3
	}

	// 4. Enter to submit
	if inpututil.IsKeyJustPressed(ebiten.KeyEnter) {
		g.submitRegistration()
	}

	// 5. Mouse clicks
	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
		mx, my := ebiten.CursorPosition()
		if idx := registerFieldClicked(sw, sh, mx, my); idx >= 0 {
			g.activeInput = idx
		} else {
			switch registerButtonClicked(sw, sh, mx, my) {
			case 0: // SUBMIT
				g.submitRegistration()
			case 1: // BACK
				g.authMu.Lock()
				g.authError = ""
				g.authMu.Unlock()
				g.passwordInput = ""
				g.confirmPasswordInput = ""
				g.activeInput = 0
				g.appPhase = AppLogin
			}
		}
	}

	return nil
}

func (g *Game) submitRegistration() {
	if g.usernameInput == "" {
		g.authMu.Lock()
		g.authError = "Username is required"
		g.authMu.Unlock()
		return
	}
	if len(g.passwordInput) < 6 {
		g.authMu.Lock()
		g.authError = "Password must be at least 6 characters"
		g.authMu.Unlock()
		return
	}
	if g.passwordInput != g.confirmPasswordInput {
		g.authMu.Lock()
		g.authError = "Passwords do not match"
		g.authMu.Unlock()
		return
	}
	g.performAuth("/register")
}

func (g *Game) updateMenu(sw, sh float64) error {
	if !inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
		return nil
	}
	mx, my := ebiten.CursorPosition()
	switch menuButtonClicked(sw, sh, mx, my) {
	case 0: // QUEUE
		if err := g.connect(); err != nil {
			g.connectErr = "Connect failed: " + err.Error()
		} else {
			g.connectErr = ""
			g.appPhase = AppGame
		}
	case 1: // STASH
		g.connectErr = ""
		g.fetchStash()
		g.stashFetchTick = 0
		g.appPhase = AppStash
	}
	return nil
}

func (g *Game) updateStash(sw, sh float64) error {
	mx, my := ebiten.CursorPosition()
	g.dragX, g.dragY = mx, my

	// Rotate dragged item.
	if g.drag.Active && inpututil.IsKeyJustPressed(ebiten.KeyR) {
		g.drag.Rotated = !g.drag.Rotated
	}

	// Hover state (no drag).
	if !g.drag.Active {
		g.hoveredStashSlot = -1
		if r, c, ok := stGCellAt(mx, my, sw, sh); ok {
			g.hoveredStashSlot = g.stash.ItemIndexAt(r, c)
		}
		g.hovStashEqSlot = stEqSlotAt(mx, my, sw, sh)
		g.hoveredBPSlot = -1
		if r, c, ok := stBPCellAt(mx, my, sw, sh); ok {
			g.hoveredBPSlot = g.inv.Backpack.ItemIndexAt(r, c)
		}
	}

	// Pick up on press.
	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) && !g.drag.Active {
		startedDrag := false
		if r, c, ok := stGCellAt(mx, my, sw, sh); ok {
			if idx := g.stash.ItemIndexAt(r, c); idx >= 0 {
				pi := g.stash.RemoveItem(idx)
				g.drag = DragState{Active: true, ItemID: pi.ID, Rotated: pi.Rotated,
					Source: "stash", SrcRow: pi.Row, SrcCol: pi.Col, SrcRot: pi.Rotated}
				startedDrag = true
			}
		}
		if !startedDrag {
			if slot := stEqSlotAt(mx, my, sw, sh); slot >= 0 && g.inv.Equipped[slot] != "" {
				g.drag = DragState{Active: true, ItemID: g.inv.Equipped[slot],
					Source: "equip", SrcSlot: slot}
				g.inv.Equipped[slot] = ""
				startedDrag = true
			}
		}
		if !startedDrag {
			if r, c, ok := stBPCellAt(mx, my, sw, sh); ok {
				if idx := g.inv.Backpack.ItemIndexAt(r, c); idx >= 0 {
					pi := g.inv.Backpack.RemoveItem(idx)
					g.drag = DragState{Active: true, ItemID: pi.ID, Rotated: pi.Rotated,
						Source: "backpack", SrcRow: pi.Row, SrcCol: pi.Col, SrcRot: pi.Rotated}
					startedDrag = true
				}
			}
		}
		if !startedDrag {
			if slot := inboxSlotAt(mx, my); slot >= 0 && slot < len(g.inbox) {
				itemID := g.inbox[slot]
				g.inbox = append(g.inbox[:slot], g.inbox[slot+1:]...)
				g.drag = DragState{Active: true, ItemID: itemID, Source: "inbox", SrcSlot: slot}
				startedDrag = true
			}
		}
		if !startedDrag {
			switch stBtnAt(mx, my, sw, sh) {
			case 0:
				g.appPhase = AppMenu
			case 1:
				if err := g.connect(); err != nil {
					g.connectErr = "Connect failed: " + err.Error()
				} else {
					g.connectErr = ""
					g.appPhase = AppGame
				}
			}
		}
	}

	// Drop on release.
	if inpututil.IsMouseButtonJustReleased(ebiten.MouseButtonLeft) && g.drag.Active {
		placed := false
		it := itemByID(g.drag.ItemID)

		// Equipment slot.
		if !placed {
			if eqSlot := stEqSlotAt(mx, my, sw, sh); eqSlot >= 0 && it != nil && it.Kind == equippedKinds[eqSlot] {
				displaced := g.inv.Equipped[eqSlot]
				canSwap := true
				if displaced != "" && g.drag.Source != "equip" {
					_, _, ok1 := g.stash.FindFirstFit(displaced, false)
					_, _, ok2 := g.stash.FindFirstFit(displaced, true)
					canSwap = ok1 || ok2
				}
				if canSwap {
					g.inv.Equipped[eqSlot] = g.drag.ItemID
					if displaced != "" {
						if g.drag.Source == "equip" {
							g.inv.Equipped[g.drag.SrcSlot] = displaced
						} else {
							r, c, ok := g.stash.FindFirstFit(displaced, false)
							rot := false
							if !ok {
								r, c, _ = g.stash.FindFirstFit(displaced, true)
								rot = true
							}
							g.stash.Place(displaced, r, c, rot)
						}
					}
					placed = true
				}
			}
		}

		// Backpack grid.
		if !placed {
			if r, c, ok := stBPCellAt(mx, my, sw, sh); ok {
				if g.inv.Backpack.CanPlace(g.drag.ItemID, r, c, g.drag.Rotated, -1) {
					g.inv.Backpack.Place(g.drag.ItemID, r, c, g.drag.Rotated)
					placed = true
				}
			}
		}

		// Stash grid.
		if !placed {
			if r, c, ok := stGCellAt(mx, my, sw, sh); ok {
				if g.stash.CanPlace(g.drag.ItemID, r, c, g.drag.Rotated, -1) {
					g.stash.Place(g.drag.ItemID, r, c, g.drag.Rotated)
					placed = true
				}
			}
		}

		if !placed {
			g.returnDragToSource()
		}
		g.drag.Active = false
		g.hoveredStashSlot = -1
		g.hovStashEqSlot = -1
		g.hoveredBPSlot = -1
		g.saveStash()
	}

	return nil
}

func (g *Game) updateGame(sw, sh float64) error {
	if inpututil.IsKeyJustPressed(ebiten.KeyTab) {
		g.invOpen = !g.invOpen
	}

	if g.invOpen {
		mx, my := ebiten.CursorPosition()
		g.hoveredBPSlot = -1
		if r, c, ok := bpCellAt(mx, my, sw, sh); ok {
			g.hoveredBPSlot = g.inv.Backpack.ItemIndexAt(r, c)
		}

		if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
			if g.hoveredBPSlot >= 0 {
				pi := g.inv.Backpack.Items[g.hoveredBPSlot]
				if it := itemByID(pi.ID); it != nil {
					target, firstMatch := -1, -1
					for i, k := range equippedKinds {
						if it.Kind == k {
							if firstMatch < 0 {
								firstMatch = i
							}
							if g.inv.Equipped[i] == "" && target < 0 {
								target = i
							}
						}
					}
					if target < 0 {
						target = firstMatch
					}
					if target >= 0 {
						if serverSlot, id, ok := g.inv.EquipFromBackpack(g.hoveredBPSlot, target); ok {
							g.sendMsg(MsgEquip, EquipPayload{Slot: serverSlot, ItemID: id})
							g.hoveredBPSlot = -1
							g.saveStash()
						}
					}
				}
			} else if eqSlot := equipSlotAt(mx, my, sw, sh); eqSlot >= 0 {
				if serverSlot, ok := g.inv.UnequipSlot(eqSlot); ok {
					g.sendMsg(MsgEquip, EquipPayload{Slot: serverSlot, ItemID: ""})
					g.saveStash()
				}
			}
		}
		return nil
	}

	g.hoveredBPSlot = -1

	var dx, dy float64
	if ebiten.IsKeyPressed(ebiten.KeyW) || ebiten.IsKeyPressed(ebiten.KeyArrowUp) {
		dy -= 1
	}
	if ebiten.IsKeyPressed(ebiten.KeyS) || ebiten.IsKeyPressed(ebiten.KeyArrowDown) {
		dy += 1
	}
	if ebiten.IsKeyPressed(ebiten.KeyA) || ebiten.IsKeyPressed(ebiten.KeyArrowLeft) {
		dx -= 1
	}
	if ebiten.IsKeyPressed(ebiten.KeyD) || ebiten.IsKeyPressed(ebiten.KeyArrowRight) {
		dx += 1
	}
	if mag := math.Sqrt(dx*dx + dy*dy); mag > 0 {
		dx /= mag
		dy /= mag
	}

	if inpututil.IsKeyJustPressed(ebiten.Key1) {
		g.activeGun = 0
	}
	if inpututil.IsKeyJustPressed(ebiten.Key2) {
		g.activeGun = 1
	}

	rotation := g.mouseRotation()

	g.inputTick++
	if g.inputTick >= 3 {
		g.inputTick = 0
		g.sendMsg(MsgInput, InputPayload{DX: dx, DY: dy, Rotation: rotation})
	}

	if ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft) {
		g.sendMsg(MsgShoot, ShootPayload{Rotation: rotation, GunSlot: g.activeGun})
	}

	return nil
}

// mouseRotation returns the angle from the local player to the mouse cursor.
func (g *Game) mouseRotation() float64 {
	snap := g.state.snapshot()
	sw := float64(g.screenW)
	sh := float64(g.screenH)

	var px, py float64
	for _, p := range snap.Players {
		if p.ID == snap.PlayerID {
			px, py = p.X, p.Y
			break
		}
	}

	camX, camY := cameraFor(px, py, snap.MapSize, sw, sh)
	screenX := (px-camX)*worldScale + sw/2
	screenY := (py-camY)*worldScale + sh/2

	mx, my := ebiten.CursorPosition()
	return math.Atan2(float64(my)-screenY, float64(mx)-screenX)
}

func (g *Game) Draw(screen *ebiten.Image) {
	sw := float64(screen.Bounds().Dx())
	sh := float64(screen.Bounds().Dy())

	switch g.appPhase {
	case AppLogin:
		g.authMu.Lock()
		errStr := g.authError
		loading := g.authLoading
		g.authMu.Unlock()
		drawLoginScreen(screen, sw, sh, g.usernameInput, g.passwordInput, g.activeInput, errStr, loading)
	case AppRegister:
		g.authMu.Lock()
		errStr := g.authError
		loading := g.authLoading
		g.authMu.Unlock()
		drawRegisterScreen(screen, sw, sh, g.usernameInput, g.passwordInput, g.confirmPasswordInput, g.activeInput, errStr, loading)
	case AppMenu:
		drawMainMenu(screen, sw, sh, g.connectErr)
	case AppStash:
		drawStashScreen(screen, sw, sh, g.inv, g.stash, g.inbox,
			g.hovStashEqSlot, g.hoveredBPSlot, g.hoveredStashSlot, g.connectErr,
			g.drag, g.dragX, g.dragY)
	case AppGame:
		g.drawGame(screen, sw, sh)
	}
}

func (g *Game) drawGame(screen *ebiten.Image, sw, sh float64) {
	snap := g.state.snapshot()

	switch snap.Phase {
	case PhaseConnecting:
		screen.Fill(colBg)
		ebitenutil.DebugPrintAt(screen, "Connecting to server...", int(sw/2)-70, int(sh/2))

	case PhaseWaiting:
		drawWaiting(screen, sw, sh, snap)

	case PhasePlaying:
		g.raysMu.Lock()
		raysCopy := make([]VisualRay, len(g.visualRays))
		copy(raysCopy, g.visualRays)
		g.raysMu.Unlock()

		g.drawWorld(screen, sw, sh, snap, g.activeGun, raysCopy)
		drawHUD(screen, sw, sh, snap)
		drawHotbar(screen, sw, sh, g.inv, g.activeGun)
		if g.invOpen {
			drawInventory(screen, sw, sh, g.inv, g.hoveredBPSlot)
		}

	case PhaseEnd:
		screen.Fill(colBg)
		ebitenutil.DebugPrintAt(screen, "Game Over — press ESC to quit", int(sw/2)-85, int(sh/2))
	}

	if snap.ErrMsg != "" {
		ebitenutil.DebugPrintAt(screen, snap.ErrMsg, 4, int(sh)-14)
	}
}

// ── Camera ────────────────────────────────────────────────────────────────────

func cameraFor(playerX, playerY, mapSize, sw, sh float64) (camX, camY float64) {
	return playerX, playerY
}

// ── Waiting screen ────────────────────────────────────────────────────────────

func drawWaiting(screen *ebiten.Image, sw, sh float64, snap Snapshot) {
	screen.Fill(colWaitBg)
	cx := int(sw / 2)
	cy := int(sh / 2)
	mins := snap.Countdown / 60
	secs := snap.Countdown % 60
	lines := []string{
		"  ESCAPE FROM PIXKOV  ",
		"",
		fmt.Sprintf("Lobby: %s", snap.LobbyID),
		fmt.Sprintf("Auto-start in: %02d:%02d", mins, secs),
		fmt.Sprintf("Players connected: %d", len(snap.Players)),
		"",
	}
	for _, pl := range snap.Players {
		mark := "  "
		if pl.ID == snap.PlayerID {
			mark = "> "
		}
		lines = append(lines, mark+pl.Name)
	}
	lines = append(lines, "", "WASD / Arrow Keys to move   ESC to quit")
	startY := cy - len(lines)*7
	for i, l := range lines {
		ebitenutil.DebugPrintAt(screen, l, cx-len(l)*3, startY+i*14)
	}
}

// ── Game world ────────────────────────────────────────────────────────────────

func (g *Game) drawWorld(screen *ebiten.Image, sw, sh float64, snap Snapshot, activeGun int, visualRays []VisualRay) {
	screen.Fill(colBg)

	// Update walking animation states
	g.animMu.Lock()
	if g.animStates == nil {
		g.animStates = make(map[string]*PlayerAnimState)
	}
	for _, p := range snap.Players {
		state, exists := g.animStates[p.ID]
		if !exists {
			state = &PlayerAnimState{
				LastX: p.X,
				LastY: p.Y,
			}
			g.animStates[p.ID] = state
		}

		dx := p.X - state.LastX
		dy := p.Y - state.LastY
		dist := math.Sqrt(dx*dx + dy*dy)

		// Threshold of 0.05 to determine movement
		isMoving := dist > 0.05

		if isMoving {
			state.WalkPhase += 0.25 // Animation cycle speed
			state.CurrentRot = 0.08 * math.Sin(state.WalkPhase)
		} else {
			state.CurrentRot *= 0.85 // Smoothly decay rotation to 0 when stopped
			if math.Abs(state.CurrentRot) < 0.001 {
				state.CurrentRot = 0
			}
		}

		// Decay gun recoil states
		state.RecoilDist *= 0.82
		state.RecoilAngle *= 0.82
		if state.RecoilDist < 0.1 {
			state.RecoilDist = 0
		}
		if state.RecoilAngle < 0.005 {
			state.RecoilAngle = 0
		}

		state.LastX = p.X
		state.LastY = p.Y
	}
	g.animMu.Unlock()

	var localX, localY float64
	for _, p := range snap.Players {
		if p.ID == snap.PlayerID {
			localX, localY = p.X, p.Y
			break
		}
	}
	camX, camY := cameraFor(localX, localY, snap.MapSize, sw, sh)

	toScreen := func(wx, wy float64) (float64, float64) {
		return (wx-camX)*worldScale + sw/2, (wy-camY)*worldScale + sh/2
	}

	mapSize := snap.MapSize

	// Grid.
	for wx := 0.0; wx <= mapSize; wx += 100 {
		x0, y0 := toScreen(wx, 0)
		x1, y1 := toScreen(wx, mapSize)
		ebitenutil.DrawLine(screen, x0, y0, x1, y1, colGrid)
	}
	for wy := 0.0; wy <= mapSize; wy += 100 {
		x0, y0 := toScreen(0, wy)
		x1, y1 := toScreen(mapSize, wy)
		ebitenutil.DrawLine(screen, x0, y0, x1, y1, colGrid)
	}

	// Map border.
	bx0, by0 := toScreen(0, 0)
	bx1, by1 := toScreen(mapSize, mapSize)
	ebitenutil.DrawLine(screen, bx0, by0, bx1, by0, colBorder)
	ebitenutil.DrawLine(screen, bx0, by1, bx1, by1, colBorder)
	ebitenutil.DrawLine(screen, bx0, by0, bx0, by1, colBorder)
	ebitenutil.DrawLine(screen, bx1, by0, bx1, by1, colBorder)

	// Players.
	for _, p := range snap.Players {
		sx, sy := toScreen(p.X, p.Y)
		if sx < -80 || sx > sw+80 || sy < -80 || sy > sh+80 {
			continue
		}
		gunSlot := 0
		if p.ID == snap.PlayerID {
			gunSlot = activeGun
		}
		g.drawPlayer(screen, sx, sy, p, gunSlot)
	}

	// Visual hitscan rays.
	for _, r := range visualRays {
		sx1, sy1 := toScreen(r.StartX, r.StartY)
		sx2, sy2 := toScreen(r.EndX, r.EndY)
		alpha := float32(r.Age) / 8.0
		vector.StrokeLine(screen, float32(sx1), float32(sy1), float32(sx2), float32(sy2),
			2.5, color.RGBA{0xff, 0xee, 0x00, uint8(alpha * 255)}, false)
	}
}

// drawPlayer renders equipped items at (sx, sy). Torso and head wobble when walking; only the gun rotates towards the mouse.
// gunSlot selects which gun to display: 0=GunID, 1=GunID2.
func (g *Game) drawPlayer(screen *ebiten.Image, sx, sy float64, p PlayerDTO, gunSlot int) {
	rot := p.Rotation
	eq := p.Equipment

	// Face the direction of the mouse (flip horizontally if looking left)
	flipX := math.Cos(rot) < 0

	// Retrieve walking and recoil animation states
	g.animMu.Lock()
	var animRot float64
	var recoilDist, recoilAngle float64
	if g.animStates != nil {
		if animState, exists := g.animStates[p.ID]; exists {
			animRot = animState.CurrentRot
			recoilDist = animState.RecoilDist
			recoilAngle = animState.RecoilAngle
		}
	}
	g.animMu.Unlock()

	// Vest / Torso - wobbles with walk animation
	if vest := itemByID(eq.VestID); vest != nil {
		drawSpriteCentered(screen, vest.Sprite(), sx, sy, animRot, vest.Scale, flipX)
	} else {
		drawSpriteCentered(screen, sprTShirt, sx, sy, animRot, vestScale, flipX)
	}

	// Gun — show whichever slot is active
	gunID := eq.GunID
	if gunSlot == 1 {
		gunID = eq.GunID2
	}
	if gun := itemByID(gunID); gun != nil {
		gw := float64(gun.Sprite().Bounds().Dx())
		gh := float64(gun.Sprite().Bounds().Dy())
		op := &ebiten.DrawImageOptions{}
		scaleY := gun.Scale
		if flipX {
			scaleY = -gun.Scale
		}

		// Apply recoil tilt (rotate barrel upwards)
		tiltDir := 1.0
		if flipX {
			tiltDir = -1.0
		}
		gunRot := rot - tiltDir*recoilAngle

		op.GeoM.Translate(-gw*0.25, -gh/2)
		op.GeoM.Scale(gun.Scale, scaleY)
		op.GeoM.Rotate(gunRot)

		// Apply recoil kickback translation along the aim vector
		gunX := sx - recoilDist*math.Cos(rot)
		gunY := sy - recoilDist*math.Sin(rot)
		op.GeoM.Translate(gunX, gunY)

		screen.DrawImage(gun.Sprite(), op)
	}

	// Helmet / Head — sits above the torso, rotating together with the torso around (sx, sy)
	vestH := 0.0
	if vest := itemByID(eq.VestID); vest != nil {
		vestH = float64(vest.Sprite().Bounds().Dy()) * vest.Scale / 2
	} else {
		vestH = float64(sprTShirt.Bounds().Dy()) * vestScale / 2
	}

	var helmH float64
	var helmSpr *ebiten.Image
	var helmScaleVal float64

	if helm := itemByID(eq.HelmetID); helm != nil {
		helmH = float64(helm.Sprite().Bounds().Dy()) * helm.Scale / 2
		helmSpr = helm.Sprite()
		helmScaleVal = helm.Scale
	} else {
		helmH = float64(sprNoHelmet.Bounds().Dy()) * helmetScale / 2
		helmSpr = sprNoHelmet
		helmScaleVal = helmetScale
	}

	// Rotate the head center position around torso origin (sx, sy) by animRot
	dy := vestH + helmH
	hx := sx + dy*math.Sin(animRot)
	hy := sy - dy*math.Cos(animRot)

	drawSpriteCentered(screen, helmSpr, hx, hy, animRot, helmScaleVal, flipX)
}

// drawSpriteCentered draws img centered at (cx, cy), rotated by rot, scaled by scale, optionally flipped horizontally.
func drawSpriteCentered(screen *ebiten.Image, img *ebiten.Image, cx, cy, rot, scale float64, flipX bool) {
	w := float64(img.Bounds().Dx())
	h := float64(img.Bounds().Dy())
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Translate(-w/2, -h/2)
	scaleX := scale
	if flipX {
		scaleX = -scale
	}
	op.GeoM.Scale(scaleX, scale)
	op.GeoM.Rotate(rot)
	op.GeoM.Translate(cx, cy)
	screen.DrawImage(img, op)
}

// ── HUD overlay ───────────────────────────────────────────────────────────────

func drawHUD(screen *ebiten.Image, sw, sh float64, snap Snapshot) {
	vector.DrawFilledRect(screen, 0, 0, float32(sw), 52, color.RGBA{0, 0, 0, 0xaa}, false)
	ebitenutil.DebugPrintAt(screen, fmt.Sprintf("Lobby: %s   Tick: %d   Players: %d", snap.LobbyID, snap.Tick, len(snap.Players)), 8, 6)

	for _, p := range snap.Players {
		if p.ID != snap.PlayerID {
			continue
		}
		const bw = 200.0
		ebitenutil.DebugPrintAt(screen, fmt.Sprintf("HP %3d", p.HP), 8, 22)
		ebitenutil.DrawRect(screen, 48, 24, bw, 10, colHPBg)
		fill := bw * float64(p.HP) / 100
		hpCol := colHPFull
		if p.HP < 50 {
			hpCol = colHPMid
		}
		if p.HP < 25 {
			hpCol = colHPLow
		}
		ebitenutil.DrawRect(screen, 48, 24, fill, 10, hpCol)
		ebitenutil.DebugPrintAt(screen, fmt.Sprintf("X:%.0f  Y:%.0f", p.X, p.Y), 8, 38)
		break
	}

	hint := "WASD:Move  LMB:Shoot  1/2:Gun  Tab:Inventory  ESC:Quit"
	ebitenutil.DebugPrintAt(screen, hint, int(sw)-len(hint)*6-8, int(sh)-16)
}

// ── Hotbar (two gun slots) ────────────────────────────────────────────────────

const (
	hotbarSlotW      = 72.0
	hotbarSlotH      = 56.0
	hotbarGap        = 8.0
	hotbarFromBottom = 80.0
)

func drawHotbar(screen *ebiten.Image, sw, sh float64, inv Inventory, activeGun int) {
	total := 2*hotbarSlotW + hotbarGap
	startX := (sw - total) / 2
	y := sh - hotbarFromBottom

	for i := 0; i < 2; i++ {
		x := startX + float64(i)*(hotbarSlotW+hotbarGap)
		itemID := inv.Equipped[i]
		it := itemByID(itemID)

		bgCol := color.RGBA{0x18, 0x18, 0x18, 0xcc}
		vector.DrawFilledRect(screen, float32(x), float32(y), hotbarSlotW, hotbarSlotH, bgCol, false)

		var borderCol color.RGBA
		if i == activeGun {
			borderCol = color.RGBA{0xff, 0xff, 0xff, 0xff}
		} else if it != nil {
			borderCol = color.RGBA{0xdd, 0xaa, 0x00, 0xff}
		} else {
			borderCol = color.RGBA{0x33, 0x33, 0x33, 0xff}
		}
		drawSlotBorder(screen, x, y, hotbarSlotW, hotbarSlotH, borderCol)

		if it != nil {
			drawSpriteInSlot(screen, it.Sprite(), x, y, hotbarSlotW, hotbarSlotH, it.Scale, 1.0, false)
			ebitenutil.DebugPrintAt(screen, it.Name, int(x)+int(hotbarSlotW/2)-len(it.Name)*3, int(y+hotbarSlotH)+2)
		}
		ebitenutil.DebugPrintAt(screen, fmt.Sprintf("%d", i+1), int(x)+4, int(y)+3)
	}
}

// ── In-game inventory panel ───────────────────────────────────────────────────

const (
	bpSlotW     = 64.0
	bpSlotH     = 64.0
	bpGap       = 6.0
	invPadding  = 16.0
	eqSlotW     = 130.0
	eqSlotH     = 54.0
	eqGap       = 8.0
	eqPadding   = 12.0
	invPanelGap = 16.0
)

var eqLabels = [4]string{"Gun 1", "Gun 2", "Helmet", "Vest"}

func eqPanelGeom(sw, sh float64) (px, py, pw, ph float64) {
	bpPW := bpCols*(bpSlotW+bpGap) - bpGap + invPadding*2
	pw = eqSlotW + 2*eqPadding
	ph = eqPadding*2 + 20 + eqGap + 4*(eqSlotH+eqGap) - eqGap
	px = sw - bpPW - 10 - invPanelGap - pw
	py = (sh - ph) / 2
	return
}

func equipSlotAt(mx, my int, sw, sh float64) int {
	px, py, _, _ := eqPanelGeom(sw, sh)
	gridX := px + eqPadding
	gridY := py + eqPadding + 20 + eqGap
	for i := 0; i < 4; i++ {
		sx := gridX
		sy := gridY + float64(i)*(eqSlotH+eqGap)
		if float64(mx) >= sx && float64(mx) < sx+eqSlotW &&
			float64(my) >= sy && float64(my) < sy+eqSlotH {
			return i
		}
	}
	return -1
}

func bpGridOrigin(sw, sh float64) (gx, gy float64) {
	panelW := float64(bpCols)*(bpSlotW+bpGap) - bpGap + invPadding*2
	panelH := invPadding*2 + 20 + bpGap + float64(bpRows)*(bpSlotH+bpGap) - bpGap
	px := sw - panelW - 10
	py := (sh - panelH) / 2
	return px + invPadding, py + invPadding + 20 + bpGap
}

func bpCellPos(sw, sh float64, row, col int) (x, y float64) {
	gx, gy := bpGridOrigin(sw, sh)
	return gx + float64(col)*(bpSlotW+bpGap), gy + float64(row)*(bpSlotH+bpGap)
}

func bpCellAt(mx, my int, sw, sh float64) (row, col int, ok bool) {
	gx, gy := bpGridOrigin(sw, sh)
	c := int((float64(mx) - gx) / (bpSlotW + bpGap))
	r := int((float64(my) - gy) / (bpSlotH + bpGap))
	if c < 0 || c >= bpCols || r < 0 || r >= bpRows {
		return 0, 0, false
	}
	cx, cy := bpCellPos(sw, sh, r, c)
	if float64(mx) >= cx && float64(mx) < cx+bpSlotW &&
		float64(my) >= cy && float64(my) < cy+bpSlotH {
		return r, c, true
	}
	return 0, 0, false
}

func drawInventory(screen *ebiten.Image, sw, sh float64, inv Inventory, hoveredBPSlot int) {
	drawEquipmentPanel(screen, sw, sh, inv)
	drawBackpackPanel(screen, sw, sh, &inv.Backpack, hoveredBPSlot)
}

func drawEquipmentPanel(screen *ebiten.Image, sw, sh float64, inv Inventory) {
	px, py, pw, ph := eqPanelGeom(sw, sh)

	vector.DrawFilledRect(screen, float32(px), float32(py), float32(pw), float32(ph),
		color.RGBA{0x0a, 0x0a, 0x14, 0xee}, false)
	drawSlotBorder(screen, px, py, pw, ph, color.RGBA{0x55, 0x55, 0x77, 0xff})

	ebitenutil.DebugPrintAt(screen, "EQUIPMENT", int(px+eqPadding), int(py+eqPadding))

	gridX := px + eqPadding
	gridY := py + eqPadding + 20 + eqGap

	for i := 0; i < 4; i++ {
		sx := gridX
		sy := gridY + float64(i)*(eqSlotH+eqGap)
		it := itemByID(inv.Equipped[i])

		bgCol := color.RGBA{0x1c, 0x1c, 0x28, 0xff}
		vector.DrawFilledRect(screen, float32(sx), float32(sy), eqSlotW, eqSlotH, bgCol, false)

		borderCol := color.RGBA{0x44, 0x44, 0x55, 0xff}
		if it != nil {
			borderCol = color.RGBA{0xdd, 0xaa, 0x00, 0xff}
		}
		drawSlotBorder(screen, sx, sy, eqSlotW, eqSlotH, borderCol)

		ebitenutil.DebugPrintAt(screen, eqLabels[i], int(sx)+4, int(sy)+3)
		if it != nil {
			drawSpriteInSlot(screen, it.Sprite(), sx, sy, eqSlotW, eqSlotH, it.Scale, 1.0, false)
			ebitenutil.DebugPrintAt(screen, it.Name, int(sx)+int(eqSlotW/2)-len(it.Name)*3, int(sy+eqSlotH)-12)
		}
	}
}

func drawBackpackPanel(screen *ebiten.Image, sw, sh float64, bp *Grid, hoveredItemIdx int) {
	panelW := float64(bpCols)*(bpSlotW+bpGap) - bpGap + invPadding*2
	panelH := invPadding*2 + 20 + bpGap + float64(bpRows)*(bpSlotH+bpGap) - bpGap
	px := sw - panelW - 10
	py := (sh - panelH) / 2

	vector.DrawFilledRect(screen, float32(px), float32(py), float32(panelW), float32(panelH),
		color.RGBA{0x0a, 0x0a, 0x14, 0xee}, false)
	drawSlotBorder(screen, px, py, panelW, panelH, color.RGBA{0x55, 0x55, 0x77, 0xff})
	ebitenutil.DebugPrintAt(screen, "BACKPACK  (click to equip)", int(px+invPadding), int(py+invPadding))

	// Empty cell backgrounds.
	for r := 0; r < bpRows; r++ {
		for c := 0; c < bpCols; c++ {
			sx, sy := bpCellPos(sw, sh, r, c)
			vector.DrawFilledRect(screen, float32(sx), float32(sy), bpSlotW, bpSlotH,
				color.RGBA{0x14, 0x14, 0x22, 0xff}, false)
			drawSlotBorder(screen, sx, sy, bpSlotW, bpSlotH, color.RGBA{0x33, 0x33, 0x44, 0xff})
		}
	}

	// Placed items.
	for idx, pi := range bp.Items {
		it := itemByID(pi.ID)
		hovered := idx == hoveredItemIdx
		w := float64(itemW(it, pi.Rotated))
		h := float64(itemH(it, pi.Rotated))
		sx, sy := bpCellPos(sw, sh, pi.Row, pi.Col)
		slotW := w*bpSlotW + (w-1)*bpGap
		slotH := h*bpSlotH + (h-1)*bpGap

		bgCol := color.RGBA{0x1c, 0x1c, 0x28, 0xff}
		if hovered {
			bgCol = color.RGBA{0x28, 0x28, 0x44, 0xff}
		}
		vector.DrawFilledRect(screen, float32(sx), float32(sy), float32(slotW), float32(slotH), bgCol, false)
		borderCol := color.RGBA{0x44, 0x44, 0x55, 0xff}
		if hovered {
			borderCol = color.RGBA{0xff, 0xff, 0x55, 0xff}
		}
		drawSlotBorder(screen, sx, sy, slotW, slotH, borderCol)
		if it != nil {
			drawSpriteInSlot(screen, it.Sprite(), sx, sy, slotW, slotH, it.Scale, 1.0, pi.Rotated)
			label := it.Name
			ebitenutil.DebugPrintAt(screen, label,
				int(sx)+int(slotW/2)-len(label)*3, int(sy+slotH)-12)
		}
	}
}

// ── Slot drawing helpers ──────────────────────────────────────────────────────

func drawSlotBorder(screen *ebiten.Image, x, y, w, h float64, c color.RGBA) {
	vector.DrawFilledRect(screen, float32(x), float32(y), float32(w), 2, c, false)
	vector.DrawFilledRect(screen, float32(x), float32(y+h-2), float32(w), 2, c, false)
	vector.DrawFilledRect(screen, float32(x), float32(y), 2, float32(h), c, false)
	vector.DrawFilledRect(screen, float32(x+w-2), float32(y), 2, float32(h), c, false)
}

func drawSpriteInSlot(screen *ebiten.Image, img *ebiten.Image, sx, sy, slotW, slotH, scale, alpha float64, rotated bool) {
	iw := float64(img.Bounds().Dx())
	ih := float64(img.Bounds().Dy())
	op := &ebiten.DrawImageOptions{}
	if rotated {
		// Rotate 90° clockwise around the sprite center, then center in slot.
		op.GeoM.Translate(-iw/2, -ih/2)
		op.GeoM.Scale(scale, scale)
		op.GeoM.Rotate(math.Pi / 2)
		op.GeoM.Translate(sx+slotW/2, sy+slotH/2)
	} else {
		op.GeoM.Scale(scale, scale)
		op.GeoM.Translate(sx+(slotW-iw*scale)/2, sy+(slotH-ih*scale)/2)
	}
	op.ColorScale.ScaleAlpha(float32(alpha))
	screen.DrawImage(img, op)
}

func (g *Game) saveStash() {
	g.authMu.Lock()
	token := g.sessionToken
	loading := g.authLoading
	g.authMu.Unlock()

	if token == "" || loading {
		return
	}

	g.wsMu.Lock()
	serverURL := g.serverURL
	g.wsMu.Unlock()

	state := clientStashState{
		Equipped:      g.inv.Equipped,
		BackpackItems: g.inv.Backpack.Items,
		StashItems:    g.stash.Items,
		InboxItems:    g.inbox,
	}

	go func() {
		reqBody, err := json.Marshal(state)
		if err != nil {
			return
		}

		base := serverURL
		base = strings.Replace(base, "ws://", "http://", 1)
		base = strings.Replace(base, "wss://", "https://", 1)
		if strings.HasSuffix(base, "/ws") {
			base = strings.TrimSuffix(base, "/ws")
		}
		httpURL := base + "/stash?token=" + token

		client := &http.Client{Timeout: 5 * time.Second}
		resp, err := client.Post(httpURL, "application/json", bytes.NewBuffer(reqBody))
		if err != nil {
			return
		}
		defer resp.Body.Close()
	}()
}

func inboxSlotAt(mx, my int) int {
	ibX, ibY := 30.0, 470.0
	for i := 0; i < 5; i++ {
		x := ibX + float64(i)*(50.0+4.0)
		if float64(mx) >= x && float64(mx) < x+50.0 &&
			float64(my) >= ibY && float64(my) < ibY+50.0 {
			return i
		}
	}
	return -1
}
