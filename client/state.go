package main

import (
	"encoding/json"
	"sync"
)

type Phase string

const (
	PhaseConnecting Phase = "connecting"
	PhaseWaiting    Phase = "waiting"
	PhasePlaying    Phase = "playing"
	PhaseEnd        Phase = "ended"
)

type State struct {
	mu        sync.RWMutex
	phase     Phase
	lobbyID   string
	playerID  string
	players   map[string]PlayerDTO
	bullets   []BulletDTO
	mapSize   float64
	countdown int
	tick      int64
	errMsg    string
}

// Snapshot is an immutable copy read each frame.
type Snapshot struct {
	Phase     Phase
	LobbyID   string
	PlayerID  string
	Players   []PlayerDTO
	Bullets   []BulletDTO
	MapSize   float64
	Countdown int
	Tick      int64
	ErrMsg    string
}

func newState() *State {
	return &State{
		phase:   PhaseConnecting,
		players: make(map[string]PlayerDTO),
		mapSize: 1000,
	}
}

func (s *State) snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	players := make([]PlayerDTO, 0, len(s.players))
	for _, p := range s.players {
		players = append(players, p)
	}
	bullets := make([]BulletDTO, len(s.bullets))
	copy(bullets, s.bullets)
	return Snapshot{
		Phase:     s.phase,
		LobbyID:   s.lobbyID,
		PlayerID:  s.playerID,
		Players:   players,
		Bullets:   bullets,
		MapSize:   s.mapSize,
		Countdown: s.countdown,
		Tick:      s.tick,
		ErrMsg:    s.errMsg,
	}
}

func (s *State) handle(env Envelope) {
	switch env.Type {
	case MsgLobbyJoined:
		var p LobbyJoinedPayload
		json.Unmarshal(env.Payload, &p)
		s.mu.Lock()
		s.lobbyID = p.LobbyID
		s.playerID = p.PlayerID
		s.phase = PhaseWaiting
		for _, pl := range p.Players {
			s.players[pl.ID] = pl
		}
		s.mu.Unlock()

	case MsgLobbyCountdown:
		var p CountdownPayload
		json.Unmarshal(env.Payload, &p)
		s.mu.Lock()
		s.countdown = p.Seconds
		s.mu.Unlock()

	case MsgPlayerJoined:
		var p PlayerJoinedPayload
		json.Unmarshal(env.Payload, &p)
		s.mu.Lock()
		s.players[p.Player.ID] = p.Player
		s.mu.Unlock()

	case MsgPlayerLeft:
		var p PlayerLeftPayload
		json.Unmarshal(env.Payload, &p)
		s.mu.Lock()
		delete(s.players, p.ID)
		s.mu.Unlock()

	case MsgGameStart:
		var p GameStartPayload
		json.Unmarshal(env.Payload, &p)
		s.mu.Lock()
		s.phase = PhasePlaying
		s.mapSize = float64(p.MapSize)
		s.players = make(map[string]PlayerDTO, len(p.Players))
		for _, pl := range p.Players {
			s.players[pl.ID] = pl
		}
		s.mu.Unlock()

	case MsgGameState:
		var p GameStatePayload
		json.Unmarshal(env.Payload, &p)
		s.mu.Lock()
		s.tick = p.Tick
		for _, pl := range p.Players {
			s.players[pl.ID] = pl
		}
		s.bullets = p.Bullets
		s.mu.Unlock()

	case MsgGameEnd:
		s.mu.Lock()
		s.phase = PhaseEnd
		s.mu.Unlock()
	}
}
