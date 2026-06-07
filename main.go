package main

import (
	"crypto/rand"
	"database/sql"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tursodatabase/go-libsql"
	"golang.org/x/crypto/bcrypt"
)

//go:embed static
var staticFiles embed.FS

type App struct {
	db           *sql.DB
	connector    *libsql.Connector
	sessions     map[string]time.Time
	mu           sync.RWMutex
	passwordHash string
}

type Key struct {
	ID       int64     `json:"id"`
	Nickname string    `json:"nickname"`
	Brand    string    `json:"brand"`
	Accounts []Account `json:"accounts,omitempty"`
}

type Account struct {
	ID           int64  `json:"id"`
	URL          string `json:"url"`
	FriendlyName string `json:"friendly_name"`
	Backup2FA    string `json:"backup_2fa"`
	Keys         []Key  `json:"keys,omitempty"`
}

func main() {
	password := os.Getenv("APP_PASSWORD")
	if password == "" {
		log.Fatal("APP_PASSWORD env var required")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		log.Fatal(err)
	}

	app := &App{
		sessions:     make(map[string]time.Time),
		passwordHash: string(hash),
	}

	app.db, app.connector, err = openDB()
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	if app.connector != nil {
		defer app.connector.Close()
	}
	defer app.db.Close()

	if err := app.initSchema(); err != nil {
		log.Fatalf("init schema: %v", err)
	}

	mux := http.NewServeMux()

	// Auth
	mux.HandleFunc("POST /api/login", app.handleLogin)
	mux.HandleFunc("POST /api/logout", app.handleLogout)

	// Keys
	mux.HandleFunc("GET /api/keys", app.auth(app.handleGetKeys))
	mux.HandleFunc("POST /api/keys", app.auth(app.handleCreateKey))
	mux.HandleFunc("PUT /api/keys/{id}", app.auth(app.handleUpdateKey))
	mux.HandleFunc("DELETE /api/keys/{id}", app.auth(app.handleDeleteKey))

	// Accounts
	mux.HandleFunc("GET /api/accounts", app.auth(app.handleGetAccounts))
	mux.HandleFunc("POST /api/accounts", app.auth(app.handleCreateAccount))
	mux.HandleFunc("PUT /api/accounts/{id}", app.auth(app.handleUpdateAccount))
	mux.HandleFunc("DELETE /api/accounts/{id}", app.auth(app.handleDeleteAccount))

	// Links
	mux.HandleFunc("POST /api/keys/{keyId}/accounts/{accountId}", app.auth(app.handleLink))
	mux.HandleFunc("DELETE /api/keys/{keyId}/accounts/{accountId}", app.auth(app.handleUnlink))

	// Static files
	sub, _ := fs.Sub(staticFiles, "static")
	mux.Handle("/", http.FileServer(http.FS(sub)))

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	log.Printf("listening on :%s", port)
	log.Fatal(http.ListenAndServe(":"+port, mux))
}

func openDB() (*sql.DB, *libsql.Connector, error) {
	dbPath := os.Getenv("DB_PATH")
	if dbPath == "" {
		dbPath = "hwkeys.db"
	}
	tursoURL := os.Getenv("TURSO_URL")
	tursoToken := os.Getenv("TURSO_AUTH_TOKEN")

	if tursoURL != "" && tursoToken != "" {
		connector, err := libsql.NewEmbeddedReplicaConnector(dbPath, tursoURL,
			libsql.WithAuthToken(tursoToken),
			libsql.WithSyncInterval(30*time.Second),
		)
		if err != nil {
			return nil, nil, fmt.Errorf("embedded replica: %w", err)
		}
		db := sql.OpenDB(connector)
		return db, connector, nil
	}

	db, err := sql.Open("libsql", "file:"+dbPath)
	if err != nil {
		return nil, nil, fmt.Errorf("local sqlite: %w", err)
	}
	return db, nil, nil
}

func (a *App) initSchema() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS keys (
			id       INTEGER PRIMARY KEY AUTOINCREMENT,
			nickname TEXT NOT NULL,
			brand    TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS accounts (
			id            INTEGER PRIMARY KEY AUTOINCREMENT,
			url           TEXT NOT NULL,
			friendly_name TEXT NOT NULL DEFAULT '',
			backup_2fa    TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS key_accounts (
			key_id     INTEGER NOT NULL REFERENCES keys(id) ON DELETE CASCADE,
			account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			PRIMARY KEY (key_id, account_id)
		)`,
	}
	for _, s := range stmts {
		if _, err := a.db.Exec(s); err != nil {
			return err
		}
	}
	return nil
}

// Auth middleware

func (a *App) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("session")
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		a.mu.RLock()
		exp, ok := a.sessions[cookie.Value]
		a.mu.RUnlock()
		if !ok || time.Now().After(exp) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func (a *App) handleLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(a.passwordHash), []byte(body.Password)); err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	token := randomToken()
	a.mu.Lock()
	a.sessions[token] = time.Now().Add(30 * 24 * time.Hour)
	a.mu.Unlock()

	http.SetCookie(w, &http.Cookie{
		Name:     "session",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   30 * 24 * 3600,
	})
	w.WriteHeader(http.StatusOK)
}

func (a *App) handleLogout(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie("session")
	if err == nil {
		a.mu.Lock()
		delete(a.sessions, cookie.Value)
		a.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{Name: "session", MaxAge: -1, Path: "/"})
	w.WriteHeader(http.StatusOK)
}

// Keys handlers

func (a *App) handleGetKeys(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.Query(`SELECT id, nickname, brand FROM keys ORDER BY nickname`)
	if err != nil {
		jsonError(w, err)
		return
	}
	defer rows.Close()
	keys := []Key{}
	for rows.Next() {
		var k Key
		if err := rows.Scan(&k.ID, &k.Nickname, &k.Brand); err != nil {
			jsonError(w, err)
			return
		}
		k.Accounts = a.accountsForKey(k.ID)
		keys = append(keys, k)
	}
	jsonOK(w, keys)
}

func (a *App) handleCreateKey(w http.ResponseWriter, r *http.Request) {
	var k Key
	if err := json.NewDecoder(r.Body).Decode(&k); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	k.Nickname = strings.TrimSpace(k.Nickname)
	if k.Nickname == "" {
		http.Error(w, "nickname required", http.StatusBadRequest)
		return
	}
	res, err := a.db.Exec(`INSERT INTO keys (nickname, brand) VALUES (?, ?)`, k.Nickname, k.Brand)
	if err != nil {
		jsonError(w, err)
		return
	}
	k.ID, _ = res.LastInsertId()
	k.Accounts = []Account{}
	w.WriteHeader(http.StatusCreated)
	jsonOK(w, k)
}

func (a *App) handleUpdateKey(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "id")
	var k Key
	if err := json.NewDecoder(r.Body).Decode(&k); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	_, err := a.db.Exec(`UPDATE keys SET nickname=?, brand=? WHERE id=?`, k.Nickname, k.Brand, id)
	if err != nil {
		jsonError(w, err)
		return
	}
	k.ID = id
	k.Accounts = a.accountsForKey(id)
	jsonOK(w, k)
}

func (a *App) handleDeleteKey(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "id")
	if _, err := a.db.Exec(`DELETE FROM keys WHERE id=?`, id); err != nil {
		jsonError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Accounts handlers

func (a *App) handleGetAccounts(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.Query(`SELECT id, url, friendly_name, backup_2fa FROM accounts ORDER BY friendly_name`)
	if err != nil {
		jsonError(w, err)
		return
	}
	defer rows.Close()
	accounts := []Account{}
	for rows.Next() {
		var acc Account
		if err := rows.Scan(&acc.ID, &acc.URL, &acc.FriendlyName, &acc.Backup2FA); err != nil {
			jsonError(w, err)
			return
		}
		acc.Keys = a.keysForAccount(acc.ID)
		accounts = append(accounts, acc)
	}
	jsonOK(w, accounts)
}

func (a *App) handleCreateAccount(w http.ResponseWriter, r *http.Request) {
	var acc Account
	if err := json.NewDecoder(r.Body).Decode(&acc); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	acc.URL = strings.TrimSpace(acc.URL)
	if acc.URL == "" {
		http.Error(w, "url required", http.StatusBadRequest)
		return
	}
	res, err := a.db.Exec(`INSERT INTO accounts (url, friendly_name, backup_2fa) VALUES (?, ?, ?)`,
		acc.URL, acc.FriendlyName, acc.Backup2FA)
	if err != nil {
		jsonError(w, err)
		return
	}
	acc.ID, _ = res.LastInsertId()
	acc.Keys = []Key{}
	w.WriteHeader(http.StatusCreated)
	jsonOK(w, acc)
}

func (a *App) handleUpdateAccount(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "id")
	var acc Account
	if err := json.NewDecoder(r.Body).Decode(&acc); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	_, err := a.db.Exec(`UPDATE accounts SET url=?, friendly_name=?, backup_2fa=? WHERE id=?`,
		acc.URL, acc.FriendlyName, acc.Backup2FA, id)
	if err != nil {
		jsonError(w, err)
		return
	}
	acc.ID = id
	acc.Keys = a.keysForAccount(id)
	jsonOK(w, acc)
}

func (a *App) handleDeleteAccount(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "id")
	if _, err := a.db.Exec(`DELETE FROM accounts WHERE id=?`, id); err != nil {
		jsonError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Link handlers

func (a *App) handleLink(w http.ResponseWriter, r *http.Request) {
	keyID := pathID(r, "keyId")
	accountID := pathID(r, "accountId")
	_, err := a.db.Exec(`INSERT OR IGNORE INTO key_accounts (key_id, account_id) VALUES (?, ?)`, keyID, accountID)
	if err != nil {
		jsonError(w, err)
		return
	}
	if a.connector != nil {
		_, _ = a.connector.Sync()
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) handleUnlink(w http.ResponseWriter, r *http.Request) {
	keyID := pathID(r, "keyId")
	accountID := pathID(r, "accountId")
	_, err := a.db.Exec(`DELETE FROM key_accounts WHERE key_id=? AND account_id=?`, keyID, accountID)
	if err != nil {
		jsonError(w, err)
		return
	}
	if a.connector != nil {
		_, _ = a.connector.Sync()
	}
	w.WriteHeader(http.StatusNoContent)
}

// DB helpers

func (a *App) accountsForKey(keyID int64) []Account {
	rows, err := a.db.Query(`
		SELECT a.id, a.url, a.friendly_name, a.backup_2fa
		FROM accounts a
		JOIN key_accounts ka ON ka.account_id = a.id
		WHERE ka.key_id = ?
		ORDER BY a.friendly_name`, keyID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var accounts []Account
	for rows.Next() {
		var acc Account
		_ = rows.Scan(&acc.ID, &acc.URL, &acc.FriendlyName, &acc.Backup2FA)
		accounts = append(accounts, acc)
	}
	if accounts == nil {
		return []Account{}
	}
	return accounts
}

func (a *App) keysForAccount(accountID int64) []Key {
	rows, err := a.db.Query(`
		SELECT k.id, k.nickname, k.brand
		FROM keys k
		JOIN key_accounts ka ON ka.key_id = k.id
		WHERE ka.account_id = ?
		ORDER BY k.nickname`, accountID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var keys []Key
	for rows.Next() {
		var k Key
		_ = rows.Scan(&k.ID, &k.Nickname, &k.Brand)
		keys = append(keys, k)
	}
	if keys == nil {
		return []Key{}
	}
	return keys
}

// Utility

func pathID(r *http.Request, name string) int64 {
	v := r.PathValue(name)
	id, _ := strconv.ParseInt(v, 10, 64)
	return id
}

func jsonOK(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func jsonError(w http.ResponseWriter, err error) {
	log.Printf("error: %v", err)
	http.Error(w, err.Error(), http.StatusInternalServerError)
}

func randomToken() string {
	b := make([]byte, 32)
	rand.Read(b)
	return hex.EncodeToString(b)
}
