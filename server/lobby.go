package main

import (
	"encoding/json"
	"log"
	"sync"
	"time"
)

const (
	MaxPlayers     = 10
	AutoStartDelay = 2 * time.Minute
	GameTickRate   = 50 * time.Millisecond // 20 Hz
)

type LobbyStatus string

const (
	StatusWaiting    LobbyStatus = "waiting"
	StatusInProgress LobbyStatus = "in_progress"
	StatusFinished   LobbyStatus = "finished"
)

type Lobby struct {
	mu      sync.RWMutex
	ID      string
	Status  LobbyStatus
	Players map[string]*Player
	bullets map[string]*Bullet
	tick    int64
	done    chan struct{}
}

func NewLobby(id string) *Lobby {
	l := &Lobby{
		ID:      id,
		Status:  StatusWaiting,
		Players: make(map[string]*Player),
		bullets: make(map[string]*Bullet),
		done:    make(chan struct{}),
	}
	go l.waitingPhase()
	return l
}

func (l *Lobby) AddPlayer(p *Player) {
	l.mu.Lock()
	l.Players[p.ID] = p
	players := l.allDTOs()
	status := string(l.Status)
	l.mu.Unlock()

	p.conn.Send(Message{
		Type: MsgLobbyJoined,
		Payload: LobbyJoinedPayload{
			LobbyID:  l.ID,
			PlayerID: p.ID,
			Status:   status,
			Players:  players,
		},
	})

	l.broadcast(Message{
		Type:    MsgPlayerJoined,
		Payload: PlayerJoinedPayload{Player: p.DTO()},
	}, p.ID)
}

func (l *Lobby) RemovePlayer(id string) {
	l.mu.Lock()
	delete(l.Players, id)
	empty := len(l.Players) == 0
	l.mu.Unlock()

	l.broadcast(Message{
		Type:    MsgPlayerLeft,
		Payload: PlayerLeftPayload{ID: id},
	}, "")

	if empty {
		l.mu.Lock()
		l.Status = StatusFinished
		l.mu.Unlock()
		select {
		case <-l.done:
		default:
			close(l.done)
		}
	}
}

func (l *Lobby) IsFull() bool {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return len(l.Players) >= MaxPlayers
}

func (l *Lobby) IsFinished() bool {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.Status == StatusFinished
}

func (l *Lobby) PlayerCount() int {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return len(l.Players)
}

func (l *Lobby) HandleInput(playerID string, inp InputPayload) {
	l.mu.RLock()
	p, ok := l.Players[playerID]
	l.mu.RUnlock()
	if ok {
		p.SetInput(inp.DX, inp.DY, inp.Rotation)
	}
}

func (l *Lobby) HandleShoot(playerID string, sh ShootPayload) {
	l.mu.RLock()
	p, ok := l.Players[playerID]
	inProgress := l.Status == StatusInProgress
	l.mu.RUnlock()

	if !ok || !inProgress {
		return
	}
	p.mu.RLock()
	var gunID string
	if sh.GunSlot == 1 {
		gunID = p.Equipment.GunID2
	} else {
		gunID = p.Equipment.GunID
	}
	x, y := p.X, p.Y
	p.mu.RUnlock()

	if gunID == "" {
		return
	}
	if !p.TryShoot(sh.GunSlot) {
		return
	}

	b := NewBullet(playerID, x, y, sh.Rotation)

	l.mu.Lock()
	l.bullets[b.ID] = b
	l.mu.Unlock()
}

func (l *Lobby) waitingPhase() {
	deadline := time.NewTimer(AutoStartDelay)
	ticker := time.NewTicker(time.Second)
	defer deadline.Stop()
	defer ticker.Stop()

	remaining := int(AutoStartDelay.Seconds())

	for {
		select {
		case <-l.done:
			return
		case <-deadline.C:
			l.startGame()
			return
		case <-ticker.C:
			remaining--
			l.broadcast(Message{
				Type:    MsgLobbyCountdown,
				Payload: CountdownPayload{Seconds: remaining},
			}, "")
		}
	}
}

func (l *Lobby) startGame() {
	l.mu.Lock()
	if l.Status != StatusWaiting {
		l.mu.Unlock()
		return
	}
	l.Status = StatusInProgress
	players := l.allDTOs()
	l.mu.Unlock()

	l.broadcast(Message{
		Type: MsgGameStart,
		Payload: GameStartPayload{
			MapSize: MapSize,
			Players: players,
		},
	}, "")

	go l.gameLoop()
}

func (l *Lobby) gameLoop() {
	ticker := time.NewTicker(GameTickRate)
	defer ticker.Stop()

	last := time.Now()

	for {
		select {
		case <-l.done:
			return
		case now := <-ticker.C:
			dt := now.Sub(last).Seconds()
			last = now

			l.mu.Lock()
			for _, p := range l.Players {
				p.Update(dt)
			}

			// Move bullets and resolve hits.
			for id, b := range l.bullets {
				b.Update(dt)
				if b.Dead {
					delete(l.bullets, id)
					continue
				}
				for _, p := range l.Players {
					if p.ID == b.OwnerID {
						continue
					}
					p.mu.RLock()
					dx := p.X - b.X
					dy := p.Y - b.Y
					p.mu.RUnlock()
					if dx*dx+dy*dy < (PlayerHitRadius+BulletRadius)*(PlayerHitRadius+BulletRadius) {
						p.mu.Lock()
						p.HP -= BulletDamage
						if p.HP < 0 {
							p.HP = 0
						}
						p.mu.Unlock()
						b.Dead = true
						delete(l.bullets, id)
						break
					}
				}
			}

			players := l.allDTOs()
			bullets := l.allBulletDTOs()
			l.tick++
			tick := l.tick
			l.mu.Unlock()

			l.broadcast(Message{
				Type: MsgGameState,
				Payload: GameStatePayload{
					Players: players,
					Bullets: bullets,
					Tick:    tick,
				},
			}, "")
		}
	}
}

func (l *Lobby) allBulletDTOs() []BulletDTO {
	dtos := make([]BulletDTO, 0, len(l.bullets))
	for _, b := range l.bullets {
		dtos = append(dtos, b.DTO())
	}
	return dtos
}

func (l *Lobby) allDTOs() []PlayerDTO {
	dtos := make([]PlayerDTO, 0, len(l.Players))
	for _, p := range l.Players {
		dtos = append(dtos, p.DTO())
	}
	return dtos
}

func (l *Lobby) broadcast(msg Message, excludeID string) {
	data, err := json.Marshal(msg)
	if err != nil {
		log.Println("broadcast marshal error:", err)
		return
	}

	l.mu.RLock()
	clients := make([]*Client, 0, len(l.Players))
	for _, p := range l.Players {
		if p.ID != excludeID {
			clients = append(clients, p.conn)
		}
	}
	l.mu.RUnlock()

	for _, c := range clients {
		c.SendRaw(data)
	}
}
