package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

func main() {
	lm := NewLobbyManager()

	http.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		handleWS(w, r, lm)
	})
	http.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		total, waiting, inProgress := lm.Stats()
		fmt.Fprintf(w, `{"total":%d,"waiting":%d,"inProgress":%d}`, total, waiting, inProgress)
	})

	go runCLI(lm)

	log.Println("Server listening on :3001  (type 'help' for commands)")
	log.Fatal(http.ListenAndServe(":3001", nil))
}

func runCLI(lm *LobbyManager) {
	scanner := bufio.NewScanner(os.Stdin)
	fmt.Print("> ")
	for scanner.Scan() {
		parts := strings.Fields(scanner.Text())
		if len(parts) == 0 {
			fmt.Print("> ")
			continue
		}
		cmd, args := parts[0], parts[1:]

		switch cmd {
		case "help":
			fmt.Println("Commands:")
			fmt.Println("  status                     — lobby counts")
			fmt.Println("  list                       — all lobbies and their players")
			fmt.Println("  start  (or /start)         — force-start the first waiting lobby")
			fmt.Println("  start <lobbyId>            — force-start a specific lobby")
			fmt.Println("  kick <lobbyId> <name>      — remove a player")

		case "status":
			total, waiting, inProgress := lm.Stats()
			fmt.Printf("total=%d  waiting=%d  in_progress=%d\n", total, waiting, inProgress)

		case "list":
			lm.mu.RLock()
			for _, l := range lm.lobbies {
				l.mu.RLock()
				fmt.Printf("[%s] status=%s players=%d\n", l.ID, l.Status, len(l.Players))
				for _, p := range l.Players {
					fmt.Printf("    %s  %s  (%.0f,%.0f) hp=%d\n", p.ID[:8], p.Name, p.X, p.Y, p.HP)
				}
				l.mu.RUnlock()
			}
			lm.mu.RUnlock()

		case "start", "/start":
			// No arg → start the first waiting lobby.
			if len(args) == 0 {
				lm.mu.RLock()
				var found *Lobby
				for _, l := range lm.lobbies {
					l.mu.RLock()
					if l.Status == StatusWaiting {
						found = l
					}
					l.mu.RUnlock()
					if found != nil {
						break
					}
				}
				lm.mu.RUnlock()
				if found == nil {
					fmt.Println("no waiting lobby found")
					break
				}
				go found.startGame()
				fmt.Println("starting", found.ID)
				break
			}
			lm.mu.RLock()
			l, ok := lm.lobbies[args[0]]
			lm.mu.RUnlock()
			if !ok {
				fmt.Println("lobby not found:", args[0])
				break
			}
			go l.startGame()
			fmt.Println("starting", args[0])

		case "kick":
			if len(args) < 2 {
				fmt.Println("usage: kick <lobbyId> <playerName>")
				break
			}
			lm.mu.RLock()
			l, ok := lm.lobbies[args[0]]
			lm.mu.RUnlock()
			if !ok {
				fmt.Println("lobby not found:", args[0])
				break
			}
			l.mu.RLock()
			var target *Player
			for _, p := range l.Players {
				if strings.EqualFold(p.Name, args[1]) {
					target = p
					break
				}
			}
			l.mu.RUnlock()
			if target == nil {
				fmt.Println("player not found:", args[1])
				break
			}
			target.conn.conn.Close()
			fmt.Println("kicked", target.Name)

		default:
			fmt.Println("unknown command — type 'help'")
		}

		fmt.Print("> ")
	}
}

func handleWS(w http.ResponseWriter, r *http.Request, lm *LobbyManager) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Println("upgrade error:", err)
		return
	}
	defer conn.Close()

	client := NewClient(conn)
	var player *Player
	var lobby *Lobby

	conn.SetReadDeadline(time.Now().Add(30 * time.Second))

	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			break
		}

		var msg struct {
			Type    string          `json:"type"`
			Payload json.RawMessage `json:"payload"`
		}
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}

		switch MsgType(msg.Type) {
		case MsgJoin:
			if player != nil {
				continue
			}
			var p JoinPayload
			json.Unmarshal(msg.Payload, &p)
			if p.Name == "" {
				p.Name = "Anonymous"
			}
			conn.SetReadDeadline(time.Time{})
			player = NewPlayer(uuid.New().String(), p.Name, client)
			lobby = lm.Join(player)

		case MsgInput:
			if player == nil || lobby == nil {
				continue
			}
			var inp InputPayload
			if err := json.Unmarshal(msg.Payload, &inp); err != nil {
				continue
			}
			lobby.HandleInput(player.ID, inp)

		case MsgShoot:
			if player == nil || lobby == nil {
				continue
			}
			var sh ShootPayload
			if err := json.Unmarshal(msg.Payload, &sh); err != nil {
				continue
			}
			lobby.HandleShoot(player.ID, sh)

		case MsgEquip:
			if player == nil {
				continue
			}
			var eq EquipPayload
			if err := json.Unmarshal(msg.Payload, &eq); err != nil {
				continue
			}
			player.SetEquipment(eq.Slot, eq.ItemID)
		}
	}

	if player != nil && lobby != nil {
		lobby.RemovePlayer(player.ID)
	}
}
