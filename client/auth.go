package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

type clientAuthReq struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type clientAuthResp struct {
	Token    string `json:"token,omitempty"`
	Username string `json:"username,omitempty"`
	Message  string `json:"message,omitempty"`
	Error    string `json:"error,omitempty"`
}

type clientStashState struct {
	Equipped      [4]string    `json:"equipped"`
	BackpackItems []PlacedItem `json:"backpack_items"`
	StashItems    []PlacedItem `json:"stash_items"`
	InboxItems    []string     `json:"inbox_items"`
}

func (g *Game) performAuth(endpoint string) {
	g.authMu.Lock()
	if g.authLoading {
		g.authMu.Unlock()
		return
	}
	g.authLoading = true
	g.authError = ""
	username := g.usernameInput
	password := g.passwordInput
	g.authMu.Unlock()

	go func() {
		var token, canonicalName, errorMsg string
		var success bool
		var loadedState *clientStashState

		defer func() {
			g.authMu.Lock()
			g.authLoading = false
			if success {
				if endpoint == "/login" {
					g.sessionToken = token
					g.playerName = canonicalName
					g.usernameInput = ""
					g.passwordInput = ""
					if loadedState != nil {
						g.inv.Equipped = loadedState.Equipped
						if loadedState.BackpackItems == nil {
							g.inv.Backpack.Items = []PlacedItem{}
						} else {
							g.inv.Backpack.Items = loadedState.BackpackItems
						}
						if loadedState.StashItems == nil {
							g.stash.Items = []PlacedItem{}
						} else {
							g.stash.Items = loadedState.StashItems
						}
						if loadedState.InboxItems == nil {
							g.inbox = []string{}
						} else {
							g.inbox = loadedState.InboxItems
						}
					}
					g.appPhase = AppMenu
				} else {
					g.authError = "Registration successful! Please login."
					g.passwordInput = ""
					g.confirmPasswordInput = ""
					g.activeInput = 1
					g.appPhase = AppLogin
				}
			} else {
				g.authError = errorMsg
			}
			g.authMu.Unlock()
		}()

		reqBody, err := json.Marshal(clientAuthReq{
			Username: username,
			Password: password,
		})
		if err != nil {
			errorMsg = "Internal error: " + err.Error()
			return
		}

		g.wsMu.Lock()
		serverURL := g.serverURL
		g.wsMu.Unlock()

		base := serverURL
		base = strings.Replace(base, "ws://", "http://", 1)
		base = strings.Replace(base, "wss://", "https://", 1)
		if strings.HasSuffix(base, "/ws") {
			base = strings.TrimSuffix(base, "/ws")
		}
		httpURL := base + endpoint

		client := &http.Client{Timeout: 5 * time.Second}
		resp, err := client.Post(httpURL, "application/json", bytes.NewBuffer(reqBody))
		if err != nil {
			errorMsg = "Network error: " + err.Error()
			return
		}
		defer resp.Body.Close()

		var authResp clientAuthResp
		if err := json.NewDecoder(resp.Body).Decode(&authResp); err != nil {
			errorMsg = "Invalid server response"
			return
		}

		if resp.StatusCode != http.StatusOK {
			if authResp.Error != "" {
				errorMsg = authResp.Error
			} else {
				errorMsg = "Server returned error: " + resp.Status
			}
			return
		}

		if endpoint == "/login" {
			if authResp.Token == "" {
				errorMsg = "Server returned empty token"
				return
			}
			token = authResp.Token
			canonicalName = authResp.Username

			// Fetch stash state from the database
			stashURL := base + "/stash?token=" + token
			stashResp, err := client.Get(stashURL)
			if err != nil {
				errorMsg = "Failed to load stash: " + err.Error()
				return
			}
			defer stashResp.Body.Close()

			if stashResp.StatusCode != http.StatusOK {
				errorMsg = "Failed to load stash: " + stashResp.Status
				return
			}

			var stashState clientStashState
			if err := json.NewDecoder(stashResp.Body).Decode(&stashState); err != nil {
				errorMsg = "Failed to parse stash data"
				return
			}
			loadedState = &stashState
		}
		success = true
	}()
}

func (g *Game) fetchStash() {
	g.authMu.Lock()
	token := g.sessionToken
	if g.authLoading {
		g.authMu.Unlock()
		return
	}
	g.authMu.Unlock()

	if token == "" {
		return
	}

	g.wsMu.Lock()
	serverURL := g.serverURL
	g.wsMu.Unlock()

	go func() {
		base := serverURL
		base = strings.Replace(base, "ws://", "http://", 1)
		base = strings.Replace(base, "wss://", "https://", 1)
		if strings.HasSuffix(base, "/ws") {
			base = strings.TrimSuffix(base, "/ws")
		}
		httpURL := base + "/stash?token=" + token

		client := &http.Client{Timeout: 5 * time.Second}
		resp, err := client.Get(httpURL)
		if err != nil {
			return
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			return
		}

		var loadedState clientStashState
		if err := json.NewDecoder(resp.Body).Decode(&loadedState); err != nil {
			return
		}

		g.authMu.Lock()
		g.inv.Equipped = loadedState.Equipped
		if loadedState.BackpackItems == nil {
			g.inv.Backpack.Items = []PlacedItem{}
		} else {
			g.inv.Backpack.Items = loadedState.BackpackItems
		}
		if loadedState.StashItems == nil {
			g.stash.Items = []PlacedItem{}
		} else {
			g.stash.Items = loadedState.StashItems
		}
		if loadedState.InboxItems == nil {
			g.inbox = []string{}
		} else {
			g.inbox = loadedState.InboxItems
		}
		g.authMu.Unlock()
	}()
}
