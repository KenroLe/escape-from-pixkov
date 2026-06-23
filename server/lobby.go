package main

import (
	"encoding/json"
	"log"
	"math"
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
	tick    int64
	done    chan struct{}
}

func NewLobby(id string) *Lobby {
	l := &Lobby{
		ID:      id,
		Status:  StatusWaiting,
		Players: make(map[string]*Player),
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
	p.mu.Lock()
	var gunID string
	if sh.GunSlot == 1 {
		gunID = p.Equipment.GunID2
	} else {
		gunID = p.Equipment.GunID
	}
	x, y := p.X, p.Y
	currDist := p.RecoilDist
	currAngle := p.RecoilAngle
	p.mu.Unlock()

	if gunID == "" {
		return
	}
	if !p.TryShoot(sh.GunSlot) {
		return
	}

	// Apply recoil for subsequent shots
	p.mu.Lock()
	p.RecoilDist += 10.0
	if p.RecoilDist > 12.0 {
		p.RecoilDist = 12.0
	}
	p.RecoilAngle += 0.20
	if p.RecoilAngle > 0.25 {
		p.RecoilAngle = 0.25
	}
	p.mu.Unlock()

	// Apply recoil tilt (rotate barrel upwards)
	flipX := math.Cos(sh.Rotation) < 0
	tiltDir := 1.0
	if flipX {
		tiltDir = -1.0
	}
	recoiledRotation := sh.Rotation - tiltDir*currAngle

	// Hitscan raycast calculation using recoiled rotation
	vx := math.Cos(recoiledRotation)
	vy := math.Sin(recoiledRotation)

	// Calculate muzzle offset to start bullets/rays from muzzle of the gun
	offset := 0.0
	switch gunID {
	case "vss":
		offset = 33.0 * 0.75 * 3.5 // gw * 0.75 * scale = 86.625
	case "ak47":
		offset = 20.0 * 0.75 * 3.5 // gw * 0.75 * scale = 52.5
	}

	// Apply recoil kickback translation along the aim vector
	gunX := x - currDist*math.Cos(sh.Rotation)
	gunY := y - currDist*math.Sin(sh.Rotation)

	startX := gunX + vx*offset
	startY := gunY + vy*offset

	// Max range for the ray
	tMin := BulletMaxDist

	// 1. Raycast against boundaries
	if vx > 0 {
		if t := (1000.0 - startX) / vx; t < tMin {
			tMin = t
		}
	} else if vx < 0 {
		if t := -startX / vx; t < tMin {
			tMin = t
		}
	}

	if vy > 0 {
		if t := (1000.0 - startY) / vy; t < tMin {
			tMin = t
		}
	} else if vy < 0 {
		if t := -startY / vy; t < tMin {
			tMin = t
		}
	}

	var hitPlayer *Player

	// 2. Raycast against other players (circles)
	l.mu.RLock()
	for _, other := range l.Players {
		if other.ID == playerID {
			continue
		}
		other.mu.RLock()
		cx, cy := other.X, other.Y
		hp := other.HP
		other.mu.RUnlock()

		if hp <= 0 {
			continue
		}

		dx := cx - startX
		dy := cy - startY
		tProj := dx*vx + dy*vy
		if tProj < 0 {
			continue // circle is behind ray
		}

		closeX := startX + tProj*vx
		closeY := startY + tProj*vy

		distSq := (closeX-cx)*(closeX-cx) + (closeY-cy)*(closeY-cy)
		const hitRadiusSq = PlayerHitRadius * PlayerHitRadius
		if distSq <= hitRadiusSq {
			tHit := tProj - math.Sqrt(hitRadiusSq-distSq)
			if tHit >= 0 && tHit < tMin {
				tMin = tHit
				hitPlayer = other
			}
		}
	}
	l.mu.RUnlock()

	// Apply hit damage if a player was hit
	if hitPlayer != nil {
		hitPlayer.mu.Lock()
		hitPlayer.HP -= BulletDamage
		if hitPlayer.HP < 0 {
			hitPlayer.HP = 0
		}
		hitPlayer.mu.Unlock()
	}

	endX := startX + vx*tMin
	endY := startY + vy*tMin

	// Broadcast the shot ray to all players in the lobby room
	l.broadcast(Message{
		Type: "game:shot",
		Payload: ShotPayload{
			OwnerID: playerID,
			StartX:  startX,
			StartY:  startY,
			EndX:    endX,
			EndY:    endY,
		},
	}, "")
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

			players := l.allDTOs()
			l.tick++
			tick := l.tick
			l.mu.Unlock()

			l.broadcast(Message{
				Type: MsgGameState,
				Payload: GameStatePayload{
					Players: players,
					Bullets: []BulletDTO{}, // empty since it is hitscan now
					Tick:    tick,
				},
			}, "")
		}
	}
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
