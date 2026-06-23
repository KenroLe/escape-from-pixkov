package main

import (
	"math"
	"time"

	"github.com/google/uuid"
)

const (
	BulletSpeed     = 700.0
	BulletDamage    = 25
	BulletMaxDist   = 950.0
	BulletRadius    = 3.0
	PlayerHitRadius = 8.0
	ShotCooldown    = 150 * time.Millisecond // ~6-7 shots/sec
)

type Bullet struct {
	ID      string
	OwnerID string
	X, Y    float64
	VX, VY  float64
	dist    float64
	Dead    bool
}

func NewBullet(ownerID string, x, y, rotation float64) *Bullet {
	return &Bullet{
		ID:      uuid.New().String(),
		OwnerID: ownerID,
		X:       x,
		Y:       y,
		VX:      math.Cos(rotation) * BulletSpeed,
		VY:      math.Sin(rotation) * BulletSpeed,
	}
}

func (b *Bullet) Update(dt float64) {
	dx := b.VX * dt
	dy := b.VY * dt
	b.X += dx
	b.Y += dy
	b.dist += math.Sqrt(dx*dx + dy*dy)
	if b.X < 0 || b.X > MapSize || b.Y < 0 || b.Y > MapSize || b.dist > BulletMaxDist {
		b.Dead = true
	}
}

func (b *Bullet) DTO() BulletDTO {
	return BulletDTO{
		ID:       b.ID,
		OwnerID:  b.OwnerID,
		X:        b.X,
		Y:        b.Y,
		Rotation: math.Atan2(b.VY, b.VX),
	}
}
