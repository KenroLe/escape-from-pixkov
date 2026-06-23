package main

import (
	"math"
	"sync"
	"time"
)

const (
	PlayerSpeed = 200.0
	MapSize     = 1000
	MaxHP       = 100
)

type Player struct {
	mu          sync.RWMutex
	ID          string
	Name        string
	X           float64
	Y           float64
	Rotation    float64
	HP          int
	Equipment   Equipment
	RecoilDist  float64
	RecoilAngle float64
	dx          float64
	dy          float64
	lastShot    time.Time
	conn        *Client
}

func NewPlayer(id, name string, conn *Client) *Player {
	return &Player{
		ID:        id,
		Name:      name,
		X:         float64(MapSize) / 2,
		Y:         float64(MapSize) / 2,
		HP:        MaxHP,
		Equipment: Equipment{}, // client syncs equipment after joining
		conn:      conn,
	}
}

// TryShoot returns true and records the shot time if the cooldown has elapsed.
// slot: 0 = gun1, 1 = gun2.
func (p *Player) TryShoot(slot int) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	var gunID string
	if slot == 1 {
		gunID = p.Equipment.GunID2
	} else {
		gunID = p.Equipment.GunID
	}
	if gunID == "" || time.Since(p.lastShot) < ShotCooldown {
		return false
	}
	p.lastShot = time.Now()
	return true
}

func (p *Player) SetEquipment(slot, itemID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch slot {
	case "gun":
		p.Equipment.GunID = itemID
	case "gun2":
		p.Equipment.GunID2 = itemID
	case "helmet":
		p.Equipment.HelmetID = itemID
	case "vest":
		p.Equipment.VestID = itemID
	}
}

func (p *Player) SetInput(dx, dy, rotation float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.dx = dx
	p.dy = dy
	p.Rotation = rotation
}

func (p *Player) Update(dt float64) {
	p.mu.Lock()
	defer p.mu.Unlock()

	dx, dy := p.dx, p.dy
	if mag := math.Sqrt(dx*dx + dy*dy); mag > 0 {
		dx /= mag
		dy /= mag
	}

	p.X = clamp(p.X+dx*PlayerSpeed*dt, 0, MapSize)
	p.Y = clamp(p.Y+dy*PlayerSpeed*dt, 0, MapSize)

	p.RecoilDist *= 0.82
	p.RecoilAngle *= 0.82
	if p.RecoilDist < 0.1 {
		p.RecoilDist = 0
	}
	if p.RecoilAngle < 0.005 {
		p.RecoilAngle = 0
	}
}

func (p *Player) DTO() PlayerDTO {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return PlayerDTO{
		ID:        p.ID,
		Name:      p.Name,
		X:         p.X,
		Y:         p.Y,
		Rotation:  p.Rotation,
		HP:        p.HP,
		Equipment: p.Equipment,
	}
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
