# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

"Escape from Pixkov" — a multiplayer top-down extraction shooter inspired by Escape from Tarkov. Real-time WebSocket-based gameplay with server-authoritative movement.

## Repo structure

```
client/    # Frontend (not yet started)
server/    # Node.js + Socket.IO game server
```

## Server

### Commands

```bash
cd server
npm run dev     # Development with hot-reload (tsx watch)
npm run build   # Compile TypeScript → dist/
npm start       # Run compiled output
```

### Architecture

**Entry point:** `src/index.ts` — sets up Express + Socket.IO, wires up socket event handlers, delegates all game logic to `LobbyManager`.

**Lobby lifecycle:**
1. `LobbyManager` creates an initial lobby on startup.
2. When a client emits `join`, they are placed into the first available `waiting` lobby. If all lobbies are full or in-progress, a new one is auto-created.
3. Each `Lobby` starts a 30-second countdown timer on creation. When it expires, the lobby transitions `waiting → in_progress` and fires a game loop at 20 Hz.
4. The game loop calls `Player.update(dt)` for every player then broadcasts `game:state` (all player positions) to everyone in the lobby room.
5. Finished empty lobbies are pruned every 60 seconds by `LobbyManager.cleanup()`.

**Server-authoritative movement:**
- Clients send `input` events: `{ dx, dy, rotation }` (dx/dy are direction components, not pixel offsets).
- The server normalises the direction vector and applies `PLAYER_SPEED` (200 units/s) server-side.
- Map bounds are clamped to `[0, MAP_SIZE]` (1000×1000).

**Socket events summary:**

| Direction | Event | Payload |
|-----------|-------|---------|
| C → S | `join` | `{ name? }` |
| C → S | `input` | `{ dx, dy, rotation }` |
| S → C | `lobby:joined` | `{ lobbyId, playerId, player, status, players[] }` |
| S → C | `lobby:countdown` | `{ seconds }` |
| S → C | `player:joined` | `{ player }` |
| S → C | `player:left` | `{ id }` |
| S → C | `game:start` | `{ mapSize, players[] }` |
| S → C | `game:state` | `{ players[], tick }` (20 Hz) |
| S → C | `game:end` | `{}` |

**Health check:** `GET http://localhost:3001/status` returns `{ total, waiting, inProgress }`.
