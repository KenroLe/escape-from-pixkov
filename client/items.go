package main

import "github.com/hajimehoshi/ebiten/v2"

type ItemKind string

const (
	KindGun    ItemKind = "gun"
	KindHelmet ItemKind = "helmet"
	KindVest   ItemKind = "vest"
)

// equippedKinds[i] is the required item kind for Inventory.Equipped slot i.
// equippedSlots[i] is the server slot name for that index.
// Slots: 0=gun1, 1=gun2, 2=helmet, 3=vest.
var (
	equippedKinds = [4]ItemKind{KindGun, KindGun, KindHelmet, KindVest}
	equippedSlots = [4]string{"gun", "gun2", "helmet", "vest"}
)

// ItemDef describes a game item.
type ItemDef struct {
	ID    string
	Kind  ItemKind
	Name  string
	Scale float64
	spr   func() *ebiten.Image
}

func (it *ItemDef) Sprite() *ebiten.Image { return it.spr() }

var catalog []*ItemDef

func initCatalog() {
	catalog = []*ItemDef{
		{ID: "vss", Kind: KindGun, Name: "VSS", Scale: gunScale,
			spr: func() *ebiten.Image { return sprGun }},
		{ID: "ak47", Kind: KindGun, Name: "AK-47", Scale: gunScale,
			spr: func() *ebiten.Image { return sprAK47 }},
		{ID: "chanka", Kind: KindHelmet, Name: "Chanka", Scale: helmetScale,
			spr: func() *ebiten.Image { return sprHelmet }},
		{ID: "green-helmet", Kind: KindHelmet, Name: "Green Helmet", Scale: helmetScale,
			spr: func() *ebiten.Image { return sprGreenHelmet }},
		{ID: "bulletproof-vest", Kind: KindVest, Name: "Vest", Scale: vestScale,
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

// ── Inventory ─────────────────────────────────────────────────────────────────

// Inventory is purely client-side; slot 0=gun, 1=helmet, 2=vest.
type Inventory struct {
	Equipped [4]string // item IDs per slot: 0=gun1, 1=gun2, 2=helmet, 3=vest ("" = empty)
	Backpack []string  // item IDs in order
}

func defaultInventory() Inventory {
	return Inventory{
		Equipped: [4]string{"vss", "ak47", "chanka", "bulletproof-vest"},
		Backpack: []string{"green-helmet"},
	}
}

// EquipFromBackpack moves the item at backpackIdx to hotbarSlot (0-based).
// Returns (serverSlot, itemID, true) on success, or ("", "", false) if the
// item kind doesn't match the target slot.
func (inv *Inventory) EquipFromBackpack(backpackIdx, slot int) (serverSlot, itemID string, ok bool) {
	if backpackIdx < 0 || backpackIdx >= len(inv.Backpack) || slot < 0 || slot >= len(equippedSlots) {
		return "", "", false
	}
	it := itemByID(inv.Backpack[backpackIdx])
	if it == nil || it.Kind != equippedKinds[slot] {
		return "", "", false
	}
	displaced := inv.Equipped[slot]
	inv.Equipped[slot] = it.ID
	inv.Backpack = append(inv.Backpack[:backpackIdx], inv.Backpack[backpackIdx+1:]...)
	if displaced != "" {
		inv.Backpack = append(inv.Backpack, displaced)
	}
	return equippedSlots[slot], it.ID, true
}

// UnequipSlot moves the item in slot back to the backpack.
func (inv *Inventory) UnequipSlot(slot int) (serverSlot string, ok bool) {
	if slot < 0 || slot >= len(equippedSlots) || inv.Equipped[slot] == "" {
		return "", false
	}
	inv.Backpack = append(inv.Backpack, inv.Equipped[slot])
	inv.Equipped[slot] = ""
	return equippedSlots[slot], true
}
