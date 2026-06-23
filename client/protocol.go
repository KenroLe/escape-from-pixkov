package main

import "encoding/json"

const (
	MsgJoin           = "join"
	MsgInput          = "input"
	MsgShoot          = "shoot"
	MsgEquip          = "equip"
	MsgItemGive       = "item:give"
	MsgLobbyJoined    = "lobby:joined"
	MsgLobbyCountdown = "lobby:countdown"
	MsgPlayerJoined   = "player:joined"
	MsgPlayerLeft     = "player:left"
	MsgGameStart      = "game:start"
	MsgGameState      = "game:state"
	MsgGameEnd        = "game:end"
	MsgGameShot       = "game:shot"
)

type ShotPayload struct {
	OwnerID string  `json:"ownerId"`
	StartX  float64 `json:"startX"`
	StartY  float64 `json:"startY"`
	EndX    float64 `json:"endX"`
	EndY    float64 `json:"endY"`
}

type Envelope struct {
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload"`
}

type JoinPayload struct {
	Name string `json:"name"`
}

type InputPayload struct {
	DX       float64 `json:"dx"`
	DY       float64 `json:"dy"`
	Rotation float64 `json:"rotation"`
}

type ShootPayload struct {
	Rotation float64 `json:"rotation"`
	GunSlot  int     `json:"gunSlot"` // 0 = gun1, 1 = gun2
}

type EquipPayload struct {
	Slot   string `json:"slot"`
	ItemID string `json:"itemId"`
}

type ItemGivePayload struct {
	ItemID string `json:"itemId"`
}

type BulletDTO struct {
	ID       string  `json:"id"`
	OwnerID  string  `json:"ownerId"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	Rotation float64 `json:"rotation"`
}

type Equipment struct {
	GunID    string `json:"gunId"`
	GunID2   string `json:"gunId2"`
	HelmetID string `json:"helmetId"`
	VestID   string `json:"vestId"`
}

type PlayerDTO struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	X         float64   `json:"x"`
	Y         float64   `json:"y"`
	Rotation  float64   `json:"rotation"`
	HP        int       `json:"hp"`
	Equipment Equipment `json:"equipment"`
}

type LobbyJoinedPayload struct {
	LobbyID  string      `json:"lobbyId"`
	PlayerID string      `json:"playerId"`
	Status   string      `json:"status"`
	Players  []PlayerDTO `json:"players"`
}

type CountdownPayload struct {
	Seconds int `json:"seconds"`
}

type PlayerJoinedPayload struct {
	Player PlayerDTO `json:"player"`
}

type PlayerLeftPayload struct {
	ID string `json:"id"`
}

type GameStartPayload struct {
	MapSize int         `json:"mapSize"`
	Players []PlayerDTO `json:"players"`
}

type GameStatePayload struct {
	Players []PlayerDTO `json:"players"`
	Bullets []BulletDTO `json:"bullets"`
	Tick    int64       `json:"tick"`
}
