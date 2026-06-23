package main

import (
	"log"
	"os"

	"github.com/hajimehoshi/ebiten/v2"
)

func main() {
	name := ""
	serverURL := "ws://localhost:3001/ws"
	if len(os.Args) > 1 {
		name = os.Args[1]
	}
	if len(os.Args) > 2 {
		serverURL = os.Args[2]
	}

	initCatalog()

	g := &Game{
		state:            newState(),
		inv:              defaultInventory(),
		stash:            defaultStash(),
		appPhase:         AppLogin,
		hoveredBPSlot:    -1,
		hoveredStashSlot: -1,
		hovStashEqSlot:   -1,
		serverURL:        serverURL,
		playerName:       name,
		usernameInput:    name,
		animStates:       make(map[string]*PlayerAnimState),
	}

	ebiten.SetWindowSize(800, 600)
	ebiten.SetWindowTitle("Escape from Pixkov")
	ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)

	if err := ebiten.RunGame(g); err != nil && err != ebiten.Termination {
		log.Fatal(err)
	}
}
