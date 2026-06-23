package main

import (
	"encoding/json"
	"fmt"
	"image/color"
	"math"
	"sync"

	"github.com/gorilla/websocket"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/ebitenutil"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// pixels per world unit
const worldScale = 1.0

// sprite scale factors — sprites are tiny pixel art, scale them up for visibility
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

// ── Game ──────────────────────────────────────────────────────────────────────

type Game struct {
	conn          *websocket.Conn
	wsMu          sync.Mutex
	state         *State
	inv           Inventory
	invOpen       bool
	hoveredBPSlot int // backpack slot under cursor (-1 = none)
	activeGun     int // 0 = gun1, 1 = gun2
	inputTick     int
	screenW       int
	screenH       int
}

func (g *Game) sendMsg(typ string, payload any) {
	data, _ := json.Marshal(map[string]any{"type": typ, "payload": payload})
	g.wsMu.Lock()
	g.conn.WriteMessage(websocket.TextMessage, data)
	g.wsMu.Unlock()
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
		if json.Unmarshal(data, &env) == nil {
			g.state.handle(env)
		}
	}
}

// ── ebiten.Game ───────────────────────────────────────────────────────────────

func (g *Game) Layout(outsideW, outsideH int) (int, int) {
	g.screenW = outsideW
	g.screenH = outsideH
	return outsideW, outsideH
}

func (g *Game) Update() error {
	if ebiten.IsKeyPressed(ebiten.KeyEscape) {
		return ebiten.Termination
	}

	// Toggle inventory panel.
	if inpututil.IsKeyJustPressed(ebiten.KeyTab) {
		g.invOpen = !g.invOpen
	}

	sw := float64(g.screenW)
	sh := float64(g.screenH)

	if g.invOpen {
		mx, my := ebiten.CursorPosition()
		g.hoveredBPSlot = backpackSlotAt(mx, my, sw, sh, len(g.inv.Backpack))

		if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
			if g.hoveredBPSlot >= 0 {
				// Click backpack item → auto-equip to best matching slot.
				// Prefer an empty slot of the right kind, fall back to first match.
				if it := itemByID(g.inv.Backpack[g.hoveredBPSlot]); it != nil {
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
						}
					}
				}
			} else if eqSlot := equipSlotAt(mx, my, sw, sh); eqSlot >= 0 {
				// Click equipment slot → unequip back to backpack.
				if serverSlot, ok := g.inv.UnequipSlot(eqSlot); ok {
					g.sendMsg(MsgEquip, EquipPayload{Slot: serverSlot, ItemID: ""})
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

	_ = sw
	_ = sh
	return nil
}

// mouseRotation returns the angle (radians) from the local player to the mouse cursor.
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
	snap := g.state.snapshot()
	sw := float64(screen.Bounds().Dx())
	sh := float64(screen.Bounds().Dy())

	switch snap.Phase {
	case PhaseConnecting:
		screen.Fill(colBg)
		ebitenutil.DebugPrintAt(screen, "Connecting to server...", int(sw/2)-70, int(sh/2))

	case PhaseWaiting:
		drawWaiting(screen, sw, sh, snap)

	case PhasePlaying:
		drawWorld(screen, sw, sh, snap, g.activeGun)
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
	camX, camY = playerX, playerY
	halfW := sw / 2 / worldScale
	halfH := sh / 2 / worldScale
	if camX-halfW < 0 {
		camX = halfW
	}
	if camY-halfH < 0 {
		camY = halfH
	}
	if camX+halfW > mapSize {
		camX = mapSize - halfW
	}
	if camY+halfH > mapSize {
		camY = mapSize - halfH
	}
	return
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

func drawWorld(screen *ebiten.Image, sw, sh float64, snap Snapshot, activeGun int) {
	screen.Fill(colBg)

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
		drawPlayer(screen, sx, sy, p, gunSlot)
	}

	// Bullets.
	const bulletScale = 4.0
	bw := float64(sprBullet.Bounds().Dx())
	bh := float64(sprBullet.Bounds().Dy())
	for _, b := range snap.Bullets {
		sx, sy := toScreen(b.X, b.Y)
		if sx < -20 || sx > sw+20 || sy < -20 || sy > sh+20 {
			continue
		}
		op := &ebiten.DrawImageOptions{}
		op.GeoM.Translate(-bw/2, -bh/2)
		op.GeoM.Scale(bulletScale, bulletScale)
		op.GeoM.Rotate(b.Rotation)
		op.GeoM.Translate(sx, sy)
		screen.DrawImage(sprBullet, op)
	}
}

// drawPlayer renders only the equipped items at (sx, sy). Only the gun rotates.
// gunSlot selects which gun to display: 0 = GunID, 1 = GunID2.
func drawPlayer(screen *ebiten.Image, sx, sy float64, p PlayerDTO, gunSlot int) {
	rot := p.Rotation
	eq := p.Equipment

	// Vest
	if vest := itemByID(eq.VestID); vest != nil {
		drawSpriteCentered(screen, vest.Sprite(), sx, sy, 0, vest.Scale)
	}

	// Gun (rotates toward cursor) — show whichever slot is active
	gunID := eq.GunID
	if gunSlot == 1 {
		gunID = eq.GunID2
	}
	if gun := itemByID(gunID); gun != nil {
		gw := float64(gun.Sprite().Bounds().Dx())
		gh := float64(gun.Sprite().Bounds().Dy())
		op := &ebiten.DrawImageOptions{}
		op.GeoM.Translate(-gw*0.25, -gh/2)
		op.GeoM.Scale(gun.Scale, gun.Scale)
		op.GeoM.Rotate(rot)
		op.GeoM.Translate(sx, sy)
		screen.DrawImage(gun.Sprite(), op)
	}

	// Helmet — sits above the torso
	if helm := itemByID(eq.HelmetID); helm != nil {
		vestH := 0.0
		if vest := itemByID(eq.VestID); vest != nil {
			vestH = float64(vest.Sprite().Bounds().Dy()) * vest.Scale / 2
		}
		helmH := float64(helm.Sprite().Bounds().Dy()) * helm.Scale / 2
		drawSpriteCentered(screen, helm.Sprite(), sx, sy-(vestH+helmH), 0, helm.Scale)
	}
}

// drawSpriteCentered draws img centered at (cx, cy), rotated by rot, scaled by scale.
func drawSpriteCentered(screen *ebiten.Image, img *ebiten.Image, cx, cy, rot, scale float64) {
	w := float64(img.Bounds().Dx())
	h := float64(img.Bounds().Dy())
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Translate(-w/2, -h/2)
	op.GeoM.Scale(scale, scale)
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

	hint := "WASD:Move  LMB:Shoot  Tab:Inventory  ESC:Quit"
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
		itemID := inv.Equipped[i] // slots 0 and 1 are gun1 and gun2
		it := itemByID(itemID)

		bgCol := color.RGBA{0x18, 0x18, 0x18, 0xcc}
		vector.DrawFilledRect(screen, float32(x), float32(y), hotbarSlotW, hotbarSlotH, bgCol, false)

		var borderCol color.RGBA
		if i == activeGun {
			borderCol = color.RGBA{0xff, 0xff, 0xff, 0xff} // active: bright white
		} else if it != nil {
			borderCol = color.RGBA{0xdd, 0xaa, 0x00, 0xff}
		} else {
			borderCol = color.RGBA{0x33, 0x33, 0x33, 0xff}
		}
		drawSlotBorder(screen, x, y, hotbarSlotW, hotbarSlotH, borderCol)

		if it != nil {
			drawSpriteInSlot(screen, it.Sprite(), x, y, hotbarSlotW, hotbarSlotH, it.Scale, 1.0)
			ebitenutil.DebugPrintAt(screen, it.Name, int(x)+int(hotbarSlotW/2)-len(it.Name)*3, int(y+hotbarSlotH)+2)
		}
		ebitenutil.DebugPrintAt(screen, fmt.Sprintf("%d", i+1), int(x)+4, int(y)+3)
	}
}

// ── Inventory panel ───────────────────────────────────────────────────────────

const (
	bpCols      = 4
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

// eqPanelGeom returns the position and size of the equipment panel.
func eqPanelGeom(sw, sh float64) (px, py, pw, ph float64) {
	bpPW := bpCols*(bpSlotW+bpGap) - bpGap + invPadding*2
	pw = eqSlotW + 2*eqPadding
	ph = eqPadding*2 + 20 + eqGap + 4*(eqSlotH+eqGap) - eqGap
	px = sw - bpPW - 10 - invPanelGap - pw
	py = (sh - ph) / 2
	return
}

// equipSlotAt returns the equipment slot index (0-3) under (mx, my), or -1.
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

// backpackSlotAt returns the backpack slot index under (mx, my), or -1.
func backpackSlotAt(mx, my int, sw, sh float64, n int) int {
	rows := (n + bpCols - 1) / bpCols
	panelW := bpCols*(bpSlotW+bpGap) - bpGap + invPadding*2
	panelH := invPadding*2 + 20 + bpGap + float64(rows)*(bpSlotH+bpGap) - bpGap

	px := sw - panelW - 10
	py := (sh - panelH) / 2

	gridX := px + invPadding
	gridY := py + invPadding + 20 + bpGap

	for i := 0; i < n; i++ {
		col := i % bpCols
		row := i / bpCols
		sx := gridX + float64(col)*(bpSlotW+bpGap)
		sy := gridY + float64(row)*(bpSlotH+bpGap)
		if float64(mx) >= sx && float64(mx) < sx+bpSlotW &&
			float64(my) >= sy && float64(my) < sy+bpSlotH {
			return i
		}
	}
	return -1
}

func drawInventory(screen *ebiten.Image, sw, sh float64, inv Inventory, hoveredBPSlot int) {
	drawEquipmentPanel(screen, sw, sh, inv)
	drawBackpackPanel(screen, sw, sh, inv, hoveredBPSlot)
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
			drawSpriteInSlot(screen, it.Sprite(), sx, sy, eqSlotW, eqSlotH, it.Scale, 1.0)
			ebitenutil.DebugPrintAt(screen, it.Name, int(sx)+int(eqSlotW/2)-len(it.Name)*3, int(sy+eqSlotH)-12)
		}
	}
}

func drawBackpackPanel(screen *ebiten.Image, sw, sh float64, inv Inventory, hoveredSlot int) {
	n := len(inv.Backpack)
	rows := (n + bpCols - 1) / bpCols
	if rows == 0 {
		rows = 1
	}

	panelW := bpCols*(bpSlotW+bpGap) - bpGap + invPadding*2
	panelH := invPadding*2 + 20 + bpGap + float64(rows)*(bpSlotH+bpGap) - bpGap

	px := sw - panelW - 10
	py := (sh - panelH) / 2

	vector.DrawFilledRect(screen, float32(px), float32(py), float32(panelW), float32(panelH),
		color.RGBA{0x0a, 0x0a, 0x14, 0xee}, false)
	drawSlotBorder(screen, px, py, panelW, panelH, color.RGBA{0x55, 0x55, 0x77, 0xff})

	ebitenutil.DebugPrintAt(screen, "BACKPACK  (click to equip)", int(px+invPadding), int(py+invPadding))

	gridX := px + invPadding
	gridY := py + invPadding + 20 + bpGap

	for i, itemID := range inv.Backpack {
		col := i % bpCols
		row := i / bpCols
		sx := gridX + float64(col)*(bpSlotW+bpGap)
		sy := gridY + float64(row)*(bpSlotH+bpGap)

		it := itemByID(itemID)
		hovered := i == hoveredSlot

		bgCol := color.RGBA{0x1c, 0x1c, 0x28, 0xff}
		if hovered {
			bgCol = color.RGBA{0x28, 0x28, 0x44, 0xff}
		}
		vector.DrawFilledRect(screen, float32(sx), float32(sy), bpSlotW, bpSlotH, bgCol, false)

		borderCol := color.RGBA{0x44, 0x44, 0x55, 0xff}
		if hovered {
			borderCol = color.RGBA{0xff, 0xff, 0x55, 0xff}
		}
		drawSlotBorder(screen, sx, sy, bpSlotW, bpSlotH, borderCol)

		if it != nil {
			drawSpriteInSlot(screen, it.Sprite(), sx, sy, bpSlotW, bpSlotH, it.Scale, 1.0)
			label := it.Name
			ebitenutil.DebugPrintAt(screen, label, int(sx)+int(bpSlotW/2)-len(label)*3, int(sy+bpSlotH)-12)
		}
	}

	if n == 0 {
		msg := "Empty"
		ebitenutil.DebugPrintAt(screen, msg, int(gridX)+int(bpCols*(bpSlotW+bpGap)/2)-len(msg)*3, int(gridY)+int(bpSlotH/2))
	}
}

// ── Slot drawing helpers ──────────────────────────────────────────────────────

func drawSlotBorder(screen *ebiten.Image, x, y, w, h float64, c color.RGBA) {
	vector.DrawFilledRect(screen, float32(x), float32(y), float32(w), 2, c, false)
	vector.DrawFilledRect(screen, float32(x), float32(y+h-2), float32(w), 2, c, false)
	vector.DrawFilledRect(screen, float32(x), float32(y), 2, float32(h), c, false)
	vector.DrawFilledRect(screen, float32(x+w-2), float32(y), 2, float32(h), c, false)
}

func drawSpriteInSlot(screen *ebiten.Image, img *ebiten.Image, sx, sy, slotW, slotH, scale, alpha float64) {
	sw2 := float64(img.Bounds().Dx()) * scale
	sh2 := float64(img.Bounds().Dy()) * scale
	sprX := sx + (slotW-sw2)/2
	sprY := sy + (slotH-sh2)/2
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Scale(scale, scale)
	op.GeoM.Translate(sprX, sprY)
	op.ColorScale.ScaleAlpha(float32(alpha))
	screen.DrawImage(img, op)
}
