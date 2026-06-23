package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
)

var db *sql.DB

const sessionTTL = 30 * 24 * time.Hour

// dummyHash prevents timing-based username enumeration.
var dummyHash []byte

func initDB(path string) error {
	var err error
	db, err = sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(1) // SQLite: single writer

	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS users (
		id            INTEGER PRIMARY KEY AUTOINCREMENT,
		username      TEXT    UNIQUE NOT NULL COLLATE NOCASE,
		password_hash TEXT    NOT NULL,
		inventory_state TEXT NOT NULL DEFAULT '{"equipped":["","","",""],"backpack_items":[],"stash_items":[],"inbox_items":[]}',
		created_at    DATETIME DEFAULT CURRENT_TIMESTAMP
	)`)
	if err != nil {
		return err
	}
	// Run migration for existing databases
	_, _ = db.Exec(`ALTER TABLE users ADD COLUMN inventory_state TEXT NOT NULL DEFAULT '{"equipped":["","","",""],"backpack_items":[],"stash_items":[],"inbox_items":[]}'`)

	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS sessions (
		token      TEXT     PRIMARY KEY,
		username   TEXT     NOT NULL,
		expires_at DATETIME NOT NULL
	)`)
	if err != nil {
		return err
	}

	dummyHash, _ = bcrypt.GenerateFromPassword([]byte("__dummy_password__"), bcrypt.DefaultCost)
	return nil
}

func validateUsername(u string) error {
	if len(u) < 2 || len(u) > 20 {
		return errors.New("username must be 2–20 characters")
	}
	for _, r := range u {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '_'
		if !ok {
			return errors.New("username: only letters, digits, and underscores")
		}
	}
	return nil
}

func registerUser(username, password string) error {
	username = strings.TrimSpace(username)
	if err := validateUsername(username); err != nil {
		return err
	}
	if len(password) < 6 {
		return errors.New("password must be at least 6 characters")
	}
	if len(password) > 72 {
		return errors.New("password too long")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	_, err = db.Exec(`INSERT INTO users (username, password_hash) VALUES (?, ?)`, username, string(hash))
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint") {
			return errors.New("username already taken")
		}
		return err
	}
	return nil
}

// loginUser validates credentials and returns a session token + canonical username.
func loginUser(username, password string) (token, canonicalName string, err error) {
	username = strings.TrimSpace(username)

	var storedName, hash string
	dbErr := db.QueryRow(
		`SELECT username, password_hash FROM users WHERE username = ?`, username,
	).Scan(&storedName, &hash)

	if dbErr != nil {
		bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
		return "", "", errors.New("invalid username or password")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err != nil {
		return "", "", errors.New("invalid username or password")
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", "", err
	}
	tok := hex.EncodeToString(raw)

	_, err = db.Exec(
		`INSERT INTO sessions (token, username, expires_at) VALUES (?, ?, ?)`,
		tok, storedName, time.Now().Add(sessionTTL),
	)
	if err != nil {
		return "", "", err
	}
	return tok, storedName, nil
}

// validateToken returns the canonical username for a valid, non-expired token.
func validateToken(token string) (string, error) {
	if token == "" {
		return "", errors.New("missing token")
	}
	var username string
	var expiresAt time.Time
	err := db.QueryRow(
		`SELECT username, expires_at FROM sessions WHERE token = ?`, token,
	).Scan(&username, &expiresAt)
	if err != nil {
		return "", errors.New("invalid token")
	}
	if time.Now().After(expiresAt) {
		db.Exec(`DELETE FROM sessions WHERE token = ?`, token)
		return "", errors.New("session expired")
	}
	return username, nil
}
