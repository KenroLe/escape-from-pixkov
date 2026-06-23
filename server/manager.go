package main

import (
	"fmt"
	"sync"
	"time"
)

type LobbyManager struct {
	mu      sync.RWMutex
	lobbies map[string]*Lobby
	counter int
}

func NewLobbyManager() *LobbyManager {
	lm := &LobbyManager{lobbies: make(map[string]*Lobby)}
	lm.mu.Lock()
	lm.newLobbyLocked()
	lm.mu.Unlock()
	go lm.cleanup()
	return lm
}

func (lm *LobbyManager) newLobbyLocked() *Lobby {
	lm.counter++
	id := fmt.Sprintf("lobby-%d", lm.counter)
	l := NewLobby(id)
	lm.lobbies[id] = l
	return l
}

func (lm *LobbyManager) Join(p *Player) *Lobby {
	lm.mu.Lock()
	defer lm.mu.Unlock()

	for _, l := range lm.lobbies {
		l.mu.RLock()
		waiting := l.Status == StatusWaiting
		full := len(l.Players) >= MaxPlayers
		l.mu.RUnlock()
		if waiting && !full {
			l.AddPlayer(p)
			return l
		}
	}

	l := lm.newLobbyLocked()
	l.AddPlayer(p)
	return l
}

func (lm *LobbyManager) Stats() (total, waiting, inProgress int) {
	lm.mu.RLock()
	defer lm.mu.RUnlock()
	total = len(lm.lobbies)
	for _, l := range lm.lobbies {
		l.mu.RLock()
		switch l.Status {
		case StatusWaiting:
			waiting++
		case StatusInProgress:
			inProgress++
		}
		l.mu.RUnlock()
	}
	return
}

func (lm *LobbyManager) cleanup() {
	t := time.NewTicker(60 * time.Second)
	defer t.Stop()
	for range t.C {
		lm.mu.Lock()
		for id, l := range lm.lobbies {
			if l.IsFinished() && l.PlayerCount() == 0 {
				delete(lm.lobbies, id)
			}
		}
		lm.mu.Unlock()
	}
}
