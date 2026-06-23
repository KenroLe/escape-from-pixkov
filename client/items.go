package main

import "github.com/hajimehoshi/ebiten/v2"

type ItemKind string

const (
	KindGun    ItemKind = "gun"
	KindHelmet ItemKind = "helmet"
	KindVest   ItemKind = "vest"
)

var (
	equippedKinds = [4]ItemKind{KindGun, KindGun, KindHelmet, KindVest}
	equippedSlots = [4]string{"gun", "gun2", "helmet", "vest"}
)

type ItemDef struct {
	ID    string
	Kind  ItemKind
	Name  string
	Scale float64
	Size  int // grid cells wide when horizontal (1 or 2)
	spr   func() *ebiten.Image
}

func (it *ItemDef) Sprite() *ebiten.Image { return it.spr() }

// itemW/itemH return the grid dimensions of an item considering rotation.
func itemW(it *ItemDef, rotated bool) int {
	if it == nil || it.Size < 2 {
		return 1
	}
	if rotated {
		return 1
	}
	return 2
}

func itemH(it *ItemDef, rotated bool) int {
	if it == nil || it.Size < 2 {
		return 1
	}
	if rotated {
		return 2
	}
	return 1
}

var catalog []*ItemDef

func initCatalog() {
	catalog = []*ItemDef{
		{ID: "vss", Kind: KindGun, Name: "VSS", Scale: gunScale, Size: 2,
			spr: func() *ebiten.Image { return sprGun }},
		{ID: "ak47", Kind: KindGun, Name: "AK-47", Scale: gunScale, Size: 2,
			spr: func() *ebiten.Image { return sprAK47 }},
		{ID: "chanka", Kind: KindHelmet, Name: "Chanka", Scale: helmetScale, Size: 1,
			spr: func() *ebiten.Image { return sprHelmet }},
		{ID: "green-helmet", Kind: KindHelmet, Name: "Green Helmet", Scale: helmetScale, Size: 1,
			spr: func() *ebiten.Image { return sprGreenHelmet }},
		{ID: "bulletproof-vest", Kind: KindVest, Name: "Vest", Scale: vestScale, Size: 1,
			spr: func() *ebiten.Image { return sprVest }},
	}
}

func itemByID(id string) *ItemDef {
	for _, it := range catalog {
		if it.ID == id {
			return it
		}
	}
	return nil
}

// ── Grid dimensions ────────────────────────────────────────────────────────────

const (
	bpCols = 5 // backpack 5 wide × 4 tall = 20 slots
	bpRows = 4
	stCols = 4 // stash 4 wide × 10 tall = 40 slots
	stRows = 10
)

// ── Grid ───────────────────────────────────────────────────────────────────────

type PlacedItem struct {
	ID      string
	Row     int
	Col     int
	Rotated bool
}

type Grid struct {
	Rows, Cols int
	Items      []PlacedItem
}

func NewGrid(rows, cols int) Grid {
	return Grid{Rows: rows, Cols: cols}
}

// occMap maps every occupied (row,col) to its index in Items.
func (g *Grid) occMap() map[[2]int]int {
	m := make(map[[2]int]int, len(g.Items)*2)
	for i, pi := range g.Items {
		it := itemByID(pi.ID)
		w := itemW(it, pi.Rotated)
		h := itemH(it, pi.Rotated)
		for r := 0; r < h; r++ {
			for c := 0; c < w; c++ {
				m[[2]int{pi.Row + r, pi.Col + c}] = i
			}
		}
	}
	return m
}

// ItemIndexAt returns the Items index for the item at (row,col), or -1.
func (g *Grid) ItemIndexAt(row, col int) int {
	if idx, ok := g.occMap()[[2]int{row, col}]; ok {
		return idx
	}
	return -1
}

// CanPlace returns true if item fits at (row,col) with rotation.
// excludeIdx: Items index to ignore in collision check (-1 = none).
func (g *Grid) CanPlace(id string, row, col int, rotated bool, excludeIdx int) bool {
	it := itemByID(id)
	w := itemW(it, rotated)
	h := itemH(it, rotated)
	if row < 0 || col < 0 || row+h > g.Rows || col+w > g.Cols {
		return false
	}
	occ := g.occMap()
	for r := 0; r < h; r++ {
		for c := 0; c < w; c++ {
			if idx, occupied := occ[[2]int{row + r, col + c}]; occupied && idx != excludeIdx {
				return false
			}
		}
	}
	return true
}

func (g *Grid) Place(id string, row, col int, rotated bool) {
	g.Items = append(g.Items, PlacedItem{ID: id, Row: row, Col: col, Rotated: rotated})
}

func (g *Grid) RemoveItem(idx int) PlacedItem {
	pi := g.Items[idx]
	g.Items = append(g.Items[:idx], g.Items[idx+1:]...)
	return pi
}

// FindFirstFit scans row-major for the first position that fits the item.
func (g *Grid) FindFirstFit(id string, rotated bool) (row, col int, ok bool) {
	for r := 0; r < g.Rows; r++ {
		for c := 0; c < g.Cols; c++ {
			if g.CanPlace(id, r, c, rotated, -1) {
				return r, c, true
			}
		}
	}
	return 0, 0, false
}

// ── Inventory ──────────────────────────────────────────────────────────────────

type Inventory struct {
	Equipped [4]string // 0=gun1, 1=gun2, 2=helmet, 3=vest ("" = empty)
	Backpack Grid
}

func defaultInventory() Inventory {
	return Inventory{Backpack: NewGrid(bpRows, bpCols)}
}

func defaultStash() Grid {
	return NewGrid(stRows, stCols)
}

// EquipFromBackpack moves the item at itemIdx (in Backpack.Items) to equipment slot.
func (inv *Inventory) EquipFromBackpack(itemIdx, slot int) (serverSlot, itemID string, ok bool) {
	if itemIdx < 0 || itemIdx >= len(inv.Backpack.Items) || slot < 0 || slot >= len(equippedSlots) {
		return "", "", false
	}
	pi := inv.Backpack.Items[itemIdx]
	it := itemByID(pi.ID)
	if it == nil || it.Kind != equippedKinds[slot] {
		return "", "", false
	}
	displaced := inv.Equipped[slot]
	if displaced != "" {
		inv.Backpack.RemoveItem(itemIdx)
		r, c, fits := inv.Backpack.FindFirstFit(displaced, false)
		drot := false
		if !fits {
			r, c, fits = inv.Backpack.FindFirstFit(displaced, true)
			drot = true
		}
		if !fits {
			// No room — restore the removed item and fail.
			inv.Backpack.Items = append(inv.Backpack.Items, pi)
			return "", "", false
		}
		inv.Equipped[slot] = pi.ID
		inv.Backpack.Place(displaced, r, c, drot)
		return equippedSlots[slot], pi.ID, true
	}
	inv.Backpack.RemoveItem(itemIdx)
	inv.Equipped[slot] = pi.ID
	return equippedSlots[slot], pi.ID, true
}

// UnequipSlot moves the item in slot to the first fitting position in Backpack.
func (inv *Inventory) UnequipSlot(slot int) (serverSlot string, ok bool) {
	if slot < 0 || slot >= len(equippedSlots) || inv.Equipped[slot] == "" {
		return "", false
	}
	itemID := inv.Equipped[slot]
	r, c, fits := inv.Backpack.FindFirstFit(itemID, false)
	rotated := false
	if !fits {
		r, c, fits = inv.Backpack.FindFirstFit(itemID, true)
		rotated = true
	}
	if !fits {
		return "", false
	}
	inv.Backpack.Place(itemID, r, c, rotated)
	inv.Equipped[slot] = ""
	return equippedSlots[slot], true
}
