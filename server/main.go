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
	if err := initDB("pixkov.db"); err != nil {
		log.Fatal("failed to initialize database:", err)
	}

	lm := NewLobbyManager()

	http.HandleFunc("/register", handleRegister)
	http.HandleFunc("/login", handleLogin)
	http.HandleFunc("/stash", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			handleGetStash(w, r)
		} else if r.Method == http.MethodPost {
			handlePostStash(w, r)
		} else {
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})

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
			fmt.Println("  give <name> <itemId>       — send item to player's stash")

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

		case "give":
			if len(args) < 2 {
				fmt.Println("usage: give <playerName> <itemId>")
				break
			}
			playerName, itemID := args[0], args[1]
			if itemID != "vss" && itemID != "ak47" && itemID != "chanka" && itemID != "green-helmet" && itemID != "bulletproof-vest" {
				fmt.Println("unknown itemId:", itemID)
				break
			}

			var found *Player
			lm.mu.RLock()
			for _, l := range lm.lobbies {
				l.mu.RLock()
				for _, p := range l.Players {
					if strings.EqualFold(p.Name, playerName) {
						found = p
						break
					}
				}
				l.mu.RUnlock()
				if found != nil {
					break
				}
			}
			lm.mu.RUnlock()

			if found != nil {
				found.conn.Send(Message{Type: MsgItemGive, Payload: ItemGivePayload{ItemID: itemID}})
				fmt.Printf("gave %q to online player %s\n", itemID, found.Name)
			} else {
				err := giveOfflinePlayerItem(playerName, itemID)
				if err != nil {
					fmt.Println("error:", err)
				} else {
					fmt.Printf("gave %q to offline player %s (saved to database)\n", itemID, playerName)
				}
			}

		default:
			fmt.Println("unknown command — type 'help'")
		}

		fmt.Print("> ")
	}
}

func handleWS(w http.ResponseWriter, r *http.Request, lm *LobbyManager) {
	token := r.URL.Query().Get("token")
	username, err := validateToken(token)
	if err != nil {
		http.Error(w, "Unauthorized: "+err.Error(), http.StatusUnauthorized)
		return
	}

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
			conn.SetReadDeadline(time.Time{})
			player = NewPlayer(uuid.New().String(), username, client)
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

type authRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type authResponse struct {
	Token    string `json:"token,omitempty"`
	Username string `json:"username,omitempty"`
	Message  string `json:"message,omitempty"`
	Error    string `json:"error,omitempty"`
}

func handleRegister(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(authResponse{Error: "Method not allowed"})
		return
	}

	var req authRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(authResponse{Error: "Invalid request payload"})
		return
	}

	if err := registerUser(req.Username, req.Password); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(authResponse{Error: err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(authResponse{Message: "Registration successful"})
}

func handleLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(authResponse{Error: "Method not allowed"})
		return
	}

	var req authRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(authResponse{Error: "Invalid request payload"})
		return
	}

	token, username, err := loginUser(req.Username, req.Password)
	if err != nil {
		w.WriteHeader(http.StatusUnauthorized)
		json.NewEncoder(w).Encode(authResponse{Error: err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(authResponse{Token: token, Username: username})
}

func handleGetStash(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]string{"error": "Method not allowed"})
		return
	}

	token := r.URL.Query().Get("token")
	username, err := validateToken(token)
	if err != nil {
		w.WriteHeader(http.StatusUnauthorized)
		json.NewEncoder(w).Encode(map[string]string{"error": "Unauthorized: " + err.Error()})
		return
	}

	var state string
	err = db.QueryRow(`SELECT inventory_state FROM users WHERE username = ?`, username).Scan(&state)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": "Database error: " + err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	w.Write([]byte(state))
}

func handlePostStash(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]string{"error": "Method not allowed"})
		return
	}

	token := r.URL.Query().Get("token")
	username, err := validateToken(token)
	if err != nil {
		w.WriteHeader(http.StatusUnauthorized)
		json.NewEncoder(w).Encode(map[string]string{"error": "Unauthorized: " + err.Error()})
		return
	}

	var body json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": "Invalid JSON payload"})
		return
	}

	_, err = db.Exec(`UPDATE users SET inventory_state = ? WHERE username = ?`, string(body), username)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": "Database error: " + err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"message": "Stash updated successfully"})
}

type dbPlacedItem struct {
	ID      string `json:"id"`
	Row     int    `json:"row"`
	Col     int    `json:"col"`
	Rotated bool   `json:"rotated"`
}

type dbInventoryState struct {
	Equipped      [4]string      `json:"equipped"`
	BackpackItems []dbPlacedItem `json:"backpack_items"`
	StashItems    []dbPlacedItem `json:"stash_items"`
	InboxItems    []string       `json:"inbox_items"`
}

func giveOfflinePlayerItem(username, itemID string) error {
	var stateStr string
	var dbUsername string
	err := db.QueryRow(`SELECT username, inventory_state FROM users WHERE username = ?`, username).Scan(&dbUsername, &stateStr)
	if err != nil {
		return fmt.Errorf("player %q not found", username)
	}

	var state dbInventoryState
	if err := json.Unmarshal([]byte(stateStr), &state); err != nil {
		return fmt.Errorf("failed to parse player inventory state: %v", err)
	}

	state.InboxItems = append(state.InboxItems, itemID)

	updatedJSON, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("failed to serialize inventory state: %v", err)
	}

	_, err = db.Exec(`UPDATE users SET inventory_state = ? WHERE username = ?`, string(updatedJSON), dbUsername)
	if err != nil {
		return fmt.Errorf("failed to save inventory to database: %v", err)
	}

	return nil
}
