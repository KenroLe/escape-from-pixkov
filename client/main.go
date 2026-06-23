package main

import (
	"fmt"
	"log"
	"os"

	"github.com/gorilla/websocket"
	"github.com/hajimehoshi/ebiten/v2"
)

func main() {
	name := "Player"
	serverURL := "ws://localhost:3001/ws"
	if len(os.Args) > 1 {
		name = os.Args[1]
	}
	if len(os.Args) > 2 {
		serverURL = os.Args[2]
	}

	conn, _, err := websocket.DefaultDialer.Dial(serverURL, nil)
	if err != nil {
		log.Fatalf("connect %s: %v", serverURL, err)
	}

	initCatalog()

	g := &Game{
		conn:          conn,
		state:         newState(),
		inv:           defaultInventory(),
		hoveredBPSlot: -1,
	}
	g.sendMsg(MsgJoin, JoinPayload{Name: name})
	go g.readLoop()

	ebiten.SetWindowSize(800, 600)
	ebiten.SetWindowTitle(fmt.Sprintf("Escape from Pixkov — %s", name))
	ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)

	if err := ebiten.RunGame(g); err != nil && err != ebiten.Termination {
		log.Fatal(err)
	}
}
