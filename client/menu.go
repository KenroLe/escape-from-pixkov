package main

import (
	"fmt"
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/ebitenutil"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// ── Shared button type ────────────────────────────────────────────────────────

type menuBtn struct {
	label      string
	x, y, w, h float64
}

func (b menuBtn) contains(mx, my int) bool {
	return float64(mx) >= b.x && float64(mx) < b.x+b.w &&
		float64(my) >= b.y && float64(my) < b.y+b.h
}

func drawBtn(screen *ebiten.Image, b menuBtn, hovered bool) {
	bg := color.RGBA{0x1a, 0x2a, 0x1a, 0xff}
	if hovered {
		bg = color.RGBA{0x28, 0x44, 0x28, 0xff}
	}
	vector.DrawFilledRect(screen, float32(b.x), float32(b.y), float32(b.w), float32(b.h), bg, false)
	drawSlotBorder(screen, b.x, b.y, b.w, b.h, color.RGBA{0x44, 0x88, 0x44, 0xff})
	ebitenutil.DebugPrintAt(screen, b.label,
		int(b.x+b.w/2)-len(b.label)*3,
		int(b.y+b.h/2)-4)
}

// ── Main menu ─────────────────────────────────────────────────────────────────

func mainMenuBtns(sw, sh float64) [2]menuBtn {
	bw, bh := 200.0, 46.0
	cx := sw/2 - bw/2
	return [2]menuBtn{
		{label: "QUEUE", x: cx, y: sh/2 - 10, w: bw, h: bh},
		{label: "STASH", x: cx, y: sh/2 + 56, w: bw, h: bh},
	}
}

func menuButtonClicked(sw, sh float64, mx, my int) int {
	for i, b := range mainMenuBtns(sw, sh) {
		if b.contains(mx, my) {
			return i
		}
	}
	return -1
}

func drawMainMenu(screen *ebiten.Image, sw, sh float64, errMsg string) {
	screen.Fill(color.RGBA{0x0a, 0x10, 0x0a, 0xff})
	title := "ESCAPE FROM PIXKOV"
	ebitenutil.DebugPrintAt(screen, title, int(sw/2)-len(title)*3, int(sh/2)-80)
	mx, my := ebiten.CursorPosition()
	for _, b := range mainMenuBtns(sw, sh) {
		drawBtn(screen, b, b.contains(mx, my))
	}
	if errMsg != "" {
		ebitenutil.DebugPrintAt(screen, errMsg, int(sw/2)-len(errMsg)*3, int(sh/2)+120)
	}
	ebitenutil.DebugPrintAt(screen, "ESC: Quit", 8, int(sh)-16)
}

// ── Stash screen geometry ─────────────────────────────────────────────────────

// Visual constants for the stash screen.
const (
	stEqSlotW = 130.0
	stEqSlotH = 52.0
	stEqGap   = 8.0

	// Backpack grid (5×4) — left side below equipment.
	stBPSlotW = 50.0
	stBPSlotH = 50.0
	stBPGap   = 4.0

	// Stash grid (4×10) — right side.
	stGSlotW = 42.0
	stGSlotH = 42.0
	stGGap   = 4.0
)

// stEqPos returns the screen position of equipment slot i (0-3).
// Layout: 2 cols × 2 rows — [Gun1][Gun2] / [Helm][Vest]
func stEqPos(i int) (x, y float64) {
	col := float64(i % 2)
	row := float64(i / 2)
	return 30 + col*(stEqSlotW+stEqGap), 90 + row*(stEqSlotH+stEqGap)
}

// stBPBase returns the top-left origin of the backpack grid in the stash screen.
func stBPBase() (bx, by float64) {
	_, lastEqY := stEqPos(2)
	return 30, lastEqY + stEqSlotH + 20
}

func stBPCellPos(row, col int) (x, y float64) {
	bx, by := stBPBase()
	return bx + float64(col)*(stBPSlotW+stBPGap), by + float64(row)*(stBPSlotH+stBPGap)
}

func stBPCellAt(mx, my int, sw, sh float64) (row, col int, ok bool) {
	bx, by := stBPBase()
	c := int((float64(mx) - bx) / (stBPSlotW + stBPGap))
	r := int((float64(my) - by) / (stBPSlotH + stBPGap))
	if c < 0 || c >= bpCols || r < 0 || r >= bpRows {
		return 0, 0, false
	}
	cx, cy := stBPCellPos(r, c)
	if float64(mx) >= cx && float64(mx) < cx+stBPSlotW &&
		float64(my) >= cy && float64(my) < cy+stBPSlotH {
		return r, c, true
	}
	return 0, 0, false
}

// stGBase returns the top-left origin of the stash grid.
func stGBase(sw float64) (bx, by float64) {
	return sw/2 + 20, 90.0
}

func stGCellPos(sw float64, row, col int) (x, y float64) {
	bx, by := stGBase(sw)
	return bx + float64(col)*(stGSlotW+stGGap), by + float64(row)*(stGSlotH+stGGap)
}

func stGCellAt(mx, my int, sw, sh float64) (row, col int, ok bool) {
	bx, by := stGBase(sw)
	c := int((float64(mx) - bx) / (stGSlotW + stGGap))
	r := int((float64(my) - by) / (stGSlotH + stGGap))
	if c < 0 || c >= stCols || r < 0 || r >= stRows {
		return 0, 0, false
	}
	cx, cy := stGCellPos(sw, r, c)
	if float64(mx) >= cx && float64(mx) < cx+stGSlotW &&
		float64(my) >= cy && float64(my) < cy+stGSlotH {
		return r, c, true
	}
	return 0, 0, false
}

func stashBtns(sw, sh float64) [2]menuBtn {
	bh := 36.0
	return [2]menuBtn{
		{label: "BACK", x: sw - 260, y: sh - 55, w: 90, h: bh},
		{label: "START RAID", x: sw - 155, y: sh - 55, w: 130, h: bh},
	}
}

func stEqSlotAt(mx, my int, sw, sh float64) int {
	for i := 0; i < 4; i++ {
		x, y := stEqPos(i)
		if float64(mx) >= x && float64(mx) < x+stEqSlotW &&
			float64(my) >= y && float64(my) < y+stEqSlotH {
			return i
		}
	}
	return -1
}

func stBtnAt(mx, my int, sw, sh float64) int {
	for i, b := range stashBtns(sw, sh) {
		if b.contains(mx, my) {
			return i
		}
	}
	return -1
}

// ── Stash screen drawing ──────────────────────────────────────────────────────

func drawStashScreen(screen *ebiten.Image, sw, sh float64,
	inv Inventory, stash Grid, inbox []string,
	hovEqSlot, hovBPSlot, hovStashSlot int, errMsg string,
	drag DragState, dragX, dragY int) {

	screen.Fill(color.RGBA{0x08, 0x08, 0x10, 0xff})
	title := "STASH"
	ebitenutil.DebugPrintAt(screen, title, int(sw/2)-len(title)*3, 10)

	var dragIt *ItemDef
	if drag.Active {
		dragIt = itemByID(drag.ItemID)
	}

	// ── Equipment ─────────────────────────────────────────────────────────────
	ebitenutil.DebugPrintAt(screen, "EQUIPMENT  (click/drag to stash)", 30, 70)
	for i := 0; i < 4; i++ {
		x, y := stEqPos(i)
		it := itemByID(inv.Equipped[i])
		hovered := i == hovEqSlot
		validTarget := drag.Active && dragIt != nil && dragIt.Kind == equippedKinds[i]

		bg := color.RGBA{0x1c, 0x1c, 0x28, 0xff}
		if hovered {
			bg = color.RGBA{0x28, 0x28, 0x44, 0xff}
		}
		vector.DrawFilledRect(screen, float32(x), float32(y), stEqSlotW, stEqSlotH, bg, false)

		border := color.RGBA{0x44, 0x44, 0x55, 0xff}
		if hovered && validTarget {
			border = color.RGBA{0x44, 0xff, 0x44, 0xff}
		} else if validTarget {
			border = color.RGBA{0x22, 0x88, 0x22, 0xff}
		} else if hovered {
			border = color.RGBA{0xff, 0xff, 0x55, 0xff}
		} else if it != nil {
			border = color.RGBA{0xdd, 0xaa, 0x00, 0xff}
		}
		drawSlotBorder(screen, x, y, stEqSlotW, stEqSlotH, border)
		ebitenutil.DebugPrintAt(screen, eqLabels[i], int(x)+4, int(y)+3)
		if it != nil {
			drawSpriteInSlot(screen, it.Sprite(), x, y, stEqSlotW, stEqSlotH, it.Scale, 1.0, false)
			ebitenutil.DebugPrintAt(screen, it.Name,
				int(x)+int(stEqSlotW/2)-len(it.Name)*3, int(y+stEqSlotH)-12)
		}
	}

	// ── Backpack grid (5×4) ───────────────────────────────────────────────────
	_, by0 := stBPBase()
	ebitenutil.DebugPrintAt(screen, "BACKPACK  (R=rotate)", 30, int(by0)-14)

	// Compute drop target for ghost highlighting.
	bpDropR, bpDropC, bpDropOK := stBPCellAt(dragX, dragY, sw, sh)

	// Empty cell backgrounds.
	for r := 0; r < bpRows; r++ {
		for c := 0; c < bpCols; c++ {
			cx, cy := stBPCellPos(r, c)
			ghostHere := drag.Active && bpDropOK && r == bpDropR && c == bpDropC
			_ = ghostHere
			vector.DrawFilledRect(screen, float32(cx), float32(cy), stBPSlotW, stBPSlotH,
				color.RGBA{0x14, 0x14, 0x22, 0xff}, false)
			drawSlotBorder(screen, cx, cy, stBPSlotW, stBPSlotH, color.RGBA{0x33, 0x33, 0x44, 0xff})
		}
	}

	// Ghost highlight on backpack.
	if drag.Active && bpDropOK && dragIt != nil {
		gw := float64(itemW(dragIt, drag.Rotated))
		gh := float64(itemH(dragIt, drag.Rotated))
		gx, gy := stBPCellPos(bpDropR, bpDropC)
		gSlotW := gw*stBPSlotW + (gw-1)*stBPGap
		gSlotH := gh*stBPSlotH + (gh-1)*stBPGap
		canDrop := inv.Backpack.CanPlace(drag.ItemID, bpDropR, bpDropC, drag.Rotated, -1)
		ghostCol := color.RGBA{0x22, 0x88, 0x22, 0x88}
		if !canDrop {
			ghostCol = color.RGBA{0x88, 0x22, 0x22, 0x88}
		}
		vector.DrawFilledRect(screen, float32(gx), float32(gy), float32(gSlotW), float32(gSlotH), ghostCol, false)
	}

	// Placed items.
	for idx, pi := range inv.Backpack.Items {
		it := itemByID(pi.ID)
		hovered := idx == hovBPSlot
		w := float64(itemW(it, pi.Rotated))
		h := float64(itemH(it, pi.Rotated))
		cx, cy := stBPCellPos(pi.Row, pi.Col)
		slotW := w*stBPSlotW + (w-1)*stBPGap
		slotH := h*stBPSlotH + (h-1)*stBPGap

		bg := color.RGBA{0x1c, 0x1c, 0x28, 0xff}
		if hovered {
			bg = color.RGBA{0x28, 0x28, 0x44, 0xff}
		}
		vector.DrawFilledRect(screen, float32(cx), float32(cy), float32(slotW), float32(slotH), bg, false)
		border := color.RGBA{0x44, 0x44, 0x55, 0xff}
		if hovered {
			border = color.RGBA{0xff, 0xff, 0x55, 0xff}
		}
		drawSlotBorder(screen, cx, cy, slotW, slotH, border)
		if it != nil {
			drawSpriteInSlot(screen, it.Sprite(), cx, cy, slotW, slotH, it.Scale, 1.0, pi.Rotated)
			ebitenutil.DebugPrintAt(screen, it.Name,
				int(cx)+int(slotW/2)-len(it.Name)*3, int(cy+slotH)-10)
		}
	}

	// ── Stash grid (4×10) ─────────────────────────────────────────────────────
	stGX, _ := stGBase(sw)
	ebitenutil.DebugPrintAt(screen, fmt.Sprintf("STASH  (%d items)", len(stash.Items)), int(stGX), 70)

	// Compute drop target for ghost highlighting.
	stDropR, stDropC, stDropOK := stGCellAt(dragX, dragY, sw, sh)

	// Empty cell backgrounds.
	for r := 0; r < stRows; r++ {
		for c := 0; c < stCols; c++ {
			cx, cy := stGCellPos(sw, r, c)
			vector.DrawFilledRect(screen, float32(cx), float32(cy), stGSlotW, stGSlotH,
				color.RGBA{0x10, 0x10, 0x1c, 0xff}, false)
			drawSlotBorder(screen, cx, cy, stGSlotW, stGSlotH, color.RGBA{0x2a, 0x2a, 0x3a, 0xff})
		}
	}

	// Ghost highlight on stash.
	if drag.Active && stDropOK && dragIt != nil {
		gw := float64(itemW(dragIt, drag.Rotated))
		gh := float64(itemH(dragIt, drag.Rotated))
		gx, gy := stGCellPos(sw, stDropR, stDropC)
		gSlotW := gw*stGSlotW + (gw-1)*stGGap
		gSlotH := gh*stGSlotH + (gh-1)*stGGap
		canDrop := stash.CanPlace(drag.ItemID, stDropR, stDropC, drag.Rotated, -1)
		ghostCol := color.RGBA{0x22, 0x88, 0x22, 0x88}
		if !canDrop {
			ghostCol = color.RGBA{0x88, 0x22, 0x22, 0x88}
		}
		vector.DrawFilledRect(screen, float32(gx), float32(gy), float32(gSlotW), float32(gSlotH), ghostCol, false)
	}

	// Placed items.
	for idx, pi := range stash.Items {
		it := itemByID(pi.ID)
		hovered := idx == hovStashSlot
		w := float64(itemW(it, pi.Rotated))
		h := float64(itemH(it, pi.Rotated))
		cx, cy := stGCellPos(sw, pi.Row, pi.Col)
		slotW := w*stGSlotW + (w-1)*stGGap
		slotH := h*stGSlotH + (h-1)*stGGap

		bg := color.RGBA{0x14, 0x14, 0x20, 0xff}
		if hovered {
			bg = color.RGBA{0x22, 0x22, 0x38, 0xff}
		}
		vector.DrawFilledRect(screen, float32(cx), float32(cy), float32(slotW), float32(slotH), bg, false)
		border := color.RGBA{0x33, 0x33, 0x44, 0xff}
		if hovered {
			border = color.RGBA{0xff, 0xff, 0x55, 0xff}
		} else if it != nil {
			border = color.RGBA{0xaa, 0x77, 0x00, 0xff}
		}
		drawSlotBorder(screen, cx, cy, slotW, slotH, border)
		if it != nil {
			drawSpriteInSlot(screen, it.Sprite(), cx, cy, slotW, slotH, it.Scale, 1.0, pi.Rotated)
			ebitenutil.DebugPrintAt(screen, it.Name,
				int(cx)+int(slotW/2)-len(it.Name)*3, int(cy+slotH)-10)
		}
	}

	// ── Inbox grid (1×5) ──────────────────────────────────────────────────────
	ibX, ibY := 30.0, 470.0
	ebitenutil.DebugPrintAt(screen, fmt.Sprintf("TEMP INBOX  (drag items, %d total)", len(inbox)), int(ibX), int(ibY)-14)

	for i := 0; i < 5; i++ {
		cx := ibX + float64(i)*(50.0+4.0)
		vector.DrawFilledRect(screen, float32(cx), float32(ibY), 50.0, 50.0,
			color.RGBA{0x1a, 0x10, 0x10, 0xff}, false)
		drawSlotBorder(screen, cx, ibY, 50.0, 50.0, color.RGBA{0x44, 0x33, 0x33, 0xff})
	}

	for i, itemID := range inbox {
		if i >= 5 {
			break
		}
		it := itemByID(itemID)
		if it != nil {
			cx := ibX + float64(i)*(50.0+4.0)
			drawSpriteInSlot(screen, it.Sprite(), cx, ibY, 50.0, 50.0, it.Scale, 1.0, false)
			ebitenutil.DebugPrintAt(screen, it.Name,
				int(cx)+25-len(it.Name)*3, int(ibY)+38)
		}
	}

	// ── Buttons ───────────────────────────────────────────────────────────────
	mx, my := ebiten.CursorPosition()
	for _, b := range stashBtns(sw, sh) {
		drawBtn(screen, b, b.contains(mx, my))
	}
	if errMsg != "" {
		ebitenutil.DebugPrintAt(screen, errMsg, int(sw)-len(errMsg)*6-8, int(sh)-30)
	}
	ebitenutil.DebugPrintAt(screen, "ESC: Main Menu   R: Rotate item", 8, int(sh)-16)

	// ── Floating drag ghost ───────────────────────────────────────────────────
	if drag.Active && dragIt != nil {
		gw := float64(itemW(dragIt, drag.Rotated))
		gh := float64(itemH(dragIt, drag.Rotated))
		fw := gw*stGSlotW + (gw-1)*stGGap
		fh := gh*stGSlotH + (gh-1)*stGGap
		fx := float64(dragX) - fw/2
		fy := float64(dragY) - fh/2
		vector.DrawFilledRect(screen, float32(fx), float32(fy), float32(fw), float32(fh),
			color.RGBA{0x28, 0x28, 0x44, 0xcc}, false)
		drawSpriteInSlot(screen, dragIt.Sprite(), fx, fy, fw, fh, dragIt.Scale, 1.0, drag.Rotated)
		drawSlotBorder(screen, fx, fy, fw, fh, color.RGBA{0xff, 0xff, 0x55, 0xff})
	}
}

// ── Login / Registration screen ───────────────────────────────────────────────

func loginBtns(sw, sh float64) (loginBtn, regBtn menuBtn) {
	bw, bh := 110.0, 36.0
	cx := sw / 2
	loginBtn = menuBtn{label: "LOGIN", x: cx - 120, y: sh/2 + 40, w: bw, h: bh}
	regBtn = menuBtn{label: "REGISTER", x: cx + 10, y: sh/2 + 40, w: bw, h: bh}
	return
}

func loginButtonClicked(sw, sh float64, mx, my int) int {
	lBtn, rBtn := loginBtns(sw, sh)
	if lBtn.contains(mx, my) {
		return 0
	}
	if rBtn.contains(mx, my) {
		return 1
	}
	return -1
}

func inputFieldClicked(sw, sh float64, mx, my int) int {
	cx := sw / 2
	cy := sh / 2
	if float64(mx) >= cx-120 && float64(mx) <= cx+120 && float64(my) >= cy-80 && float64(my) <= cy-44 {
		return 0
	}
	if float64(mx) >= cx-120 && float64(mx) <= cx+120 && float64(my) >= cy-20 && float64(my) <= cy+16 {
		return 1
	}
	return -1
}

func registerBtns(sw, sh float64) (submitBtn, backBtn menuBtn) {
	bw, bh := 110.0, 36.0
	cx := sw / 2
	submitBtn = menuBtn{label: "SUBMIT", x: cx - 120, y: sh/2 + 70, w: bw, h: bh}
	backBtn = menuBtn{label: "BACK", x: cx + 10, y: sh/2 + 70, w: bw, h: bh}
	return
}

func registerButtonClicked(sw, sh float64, mx, my int) int {
	sBtn, bBtn := registerBtns(sw, sh)
	if sBtn.contains(mx, my) {
		return 0
	}
	if bBtn.contains(mx, my) {
		return 1
	}
	return -1
}

func registerFieldClicked(sw, sh float64, mx, my int) int {
	cx := sw / 2
	cy := sh / 2
	if float64(mx) >= cx-120 && float64(mx) <= cx+120 && float64(my) >= cy-110 && float64(my) <= cy-74 {
		return 0
	}
	if float64(mx) >= cx-120 && float64(mx) <= cx+120 && float64(my) >= cy-50 && float64(my) <= cy-14 {
		return 1
	}
	if float64(mx) >= cx-120 && float64(mx) <= cx+120 && float64(my) >= cy+10 && float64(my) <= cy+46 {
		return 2
	}
	return -1
}

func drawInputBox(screen *ebiten.Image, label string, val string, x, y, w, h float64, active bool, mask bool) {
	bg := color.RGBA{0x10, 0x18, 0x10, 0xff}
	if active {
		bg = color.RGBA{0x18, 0x24, 0x18, 0xff}
	}
	vector.DrawFilledRect(screen, float32(x), float32(y), float32(w), float32(h), bg, false)

	border := color.RGBA{0x33, 0x66, 0x33, 0xff}
	if active {
		border = color.RGBA{0x66, 0xcc, 0x66, 0xff}
	}
	drawSlotBorder(screen, x, y, w, h, border)

	ebitenutil.DebugPrintAt(screen, label, int(x), int(y)-18)

	displayVal := val
	if mask {
		displayVal = ""
		for i := 0; i < len(val); i++ {
			displayVal += "*"
		}
	}
	if active {
		displayVal += "_"
	}
	ebitenutil.DebugPrintAt(screen, displayVal, int(x)+8, int(y+h/2)-4)
}

func drawLoginScreen(screen *ebiten.Image, sw, sh float64, username, password string, activeInput int, errStr string, loading bool) {
	screen.Fill(color.RGBA{0x0a, 0x10, 0x0a, 0xff})

	title := "ESCAPE FROM PIXKOV"
	ebitenutil.DebugPrintAt(screen, title, int(sw/2)-len(title)*3, int(sh/2)-160)

	subtitle := "SIGN IN"
	ebitenutil.DebugPrintAt(screen, subtitle, int(sw/2)-len(subtitle)*3, int(sh/2)-130)

	cx := sw / 2
	cy := sh / 2

	drawInputBox(screen, "USERNAME", username, cx-120, cy-80, 240, 36, activeInput == 0, false)
	drawInputBox(screen, "PASSWORD (min 6 chars)", password, cx-120, cy-20, 240, 36, activeInput == 1, true)

	lBtn, rBtn := loginBtns(sw, sh)
	mx, my := ebiten.CursorPosition()
	drawBtn(screen, lBtn, lBtn.contains(mx, my) && !loading)
	drawBtn(screen, rBtn, rBtn.contains(mx, my) && !loading)

	if loading {
		loadingText := "Connecting..."
		ebitenutil.DebugPrintAt(screen, loadingText, int(cx)-len(loadingText)*3, int(cy)+100)
	} else if errStr != "" {
		ebitenutil.DebugPrintAt(screen, errStr, int(cx)-len(errStr)*3, int(cy)+100)
	}

	hint := "TAB: Switch Field   ENTER: Submit   ESC: Quit"
	ebitenutil.DebugPrintAt(screen, hint, int(cx)-len(hint)*3, int(cy)+140)
}

func drawRegisterScreen(screen *ebiten.Image, sw, sh float64, username, password, confirm string, activeInput int, errStr string, loading bool) {
	screen.Fill(color.RGBA{0x0a, 0x10, 0x0a, 0xff})

	title := "ESCAPE FROM PIXKOV"
	ebitenutil.DebugPrintAt(screen, title, int(sw/2)-len(title)*3, int(sh/2)-180)

	subtitle := "CREATE AN ACCOUNT"
	ebitenutil.DebugPrintAt(screen, subtitle, int(sw/2)-len(subtitle)*3, int(sh/2)-150)

	cx := sw / 2
	cy := sh / 2

	drawInputBox(screen, "USERNAME", username, cx-120, cy-110, 240, 36, activeInput == 0, false)
	drawInputBox(screen, "PASSWORD (min 6 chars)", password, cx-120, cy-50, 240, 36, activeInput == 1, true)
	drawInputBox(screen, "REPEAT PASSWORD", confirm, cx-120, cy+10, 240, 36, activeInput == 2, true)

	sBtn, bBtn := registerBtns(sw, sh)
	mx, my := ebiten.CursorPosition()
	drawBtn(screen, sBtn, sBtn.contains(mx, my) && !loading)
	drawBtn(screen, bBtn, bBtn.contains(mx, my) && !loading)

	if loading {
		loadingText := "Registering..."
		ebitenutil.DebugPrintAt(screen, loadingText, int(cx)-len(loadingText)*3, int(cy)+125)
	} else if errStr != "" {
		ebitenutil.DebugPrintAt(screen, errStr, int(cx)-len(errStr)*3, int(cy)+125)
	}

	hint := "TAB: Switch Field   ENTER: Submit   ESC: Cancel"
	ebitenutil.DebugPrintAt(screen, hint, int(cx)-len(hint)*3, int(cy)+155)
}
