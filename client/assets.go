package main

import (
	"bytes"
	_ "embed"
	"image"
	_ "image/png"

	"github.com/hajimehoshi/ebiten/v2"
)

//go:embed assets/helmets/chanka.png
var bytesHelmet []byte

//go:embed assets/helmets/green-helmet.png
var bytesGreenHelmet []byte

//go:embed assets/torso/bulletproof-vest.png
var bytesVest []byte

//go:embed assets/helmets/no-helmet.png
var bytesNoHelmet []byte

//go:embed assets/torso/t-shirt.png
var bytesTShirt []byte

//go:embed assets/guns/vss.png
var bytesGun []byte

//go:embed assets/guns/ak47.png
var bytesAK47 []byte

//go:embed assets/bullet.png
var bytesBullet []byte

var (
	sprHelmet      *ebiten.Image
	sprGreenHelmet *ebiten.Image
	sprVest        *ebiten.Image
	sprGun         *ebiten.Image
	sprAK47        *ebiten.Image
	sprBullet      *ebiten.Image
	sprNoHelmet    *ebiten.Image
	sprTShirt      *ebiten.Image
)

func init() {
	sprHelmet = mustSpr(bytesHelmet)
	sprGreenHelmet = mustSpr(bytesGreenHelmet)
	sprVest = mustSpr(bytesVest)
	sprGun = mustSpr(bytesGun)
	sprAK47 = mustSpr(bytesAK47)
	sprBullet = mustSpr(bytesBullet)
	sprNoHelmet = mustSpr(bytesNoHelmet)
	sprTShirt = mustSpr(bytesTShirt)
}

func mustSpr(b []byte) *ebiten.Image {
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		panic(err)
	}
	return ebiten.NewImageFromImage(img)
}
