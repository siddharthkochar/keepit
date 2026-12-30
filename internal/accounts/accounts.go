// Package accounts holds users, sessions, API tokens, invites and settings.
package accounts

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode"

	"keepit/internal/store"
)

var (
	ErrWrongPassword = errors.New("The name or password is wrong.")
	ErrTooMany       = errors.New("Too many attempts. Wait a few minutes and try again.")
	ErrNameTaken     = errors.New("That name is already in use.")
	ErrBadName       = errors.New("Choose a name of up to 40 characters.")
	ErrBadPassword   = errors.New("The password needs 8 to 200 characters.")
	ErrSetupDone     = errors.New("The first account already exists.")
	ErrBadInvite     = errors.New("This invite is not valid any more.")
	ErrNotFound      = errors.New("That does not exist.")
)

const schema = `
CREATE TABLE IF NOT EXISTS users(id TEXT PRIMARY KEY, name TEXT NOT NULL UNIQUE COLLATE NOCASE, hash TEXT NOT NULL,
 admin INTEGER NOT NULL, disabled INTEGER NOT NULL DEFAULT 0, storageLimit INTEGER NOT NULL DEFAULT 0,
 saveKey TEXT NOT NULL UNIQUE, created INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS sessions(hash TEXT PRIMARY KEY, user TEXT NOT NULL, expires INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS tokens(id TEXT PRIMARY KEY, user TEXT NOT NULL, name TEXT NOT NULL, hash TEXT NOT NULL UNIQUE, created INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS invites(hash TEXT PRIMARY KEY, expires INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS settings(key TEXT PRIMARY KEY, value TEXT NOT NULL);`

type User struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Admin        bool   `json:"admin"`
	Disabled     bool   `json:"-"`
	StorageLimit int64  `json:"-"` // bytes, 0 for no limit
}

type Accounts struct {
	db      *sql.DB
	limit   *limiter
	private private
	shares  shares
}

// New prepares the tables in the given database (config/app.db).
func New(db *sql.DB) (*Accounts, error) {
	if _, err := db.Exec(schema); err != nil {
		return nil, err
	}
	a := &Accounts{db: db, limit: newLimiter()}
	return a, errors.Join(a.loadPrivate(), a.loadShares())
}

func secret() string {
	b := make([]byte, 24)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// digest is how tokens, sessions and invite codes are stored. They are long and
// random, so a fast hash is enough.
func digest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func validName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 40 || strings.ContainsFunc(name, unicode.IsControl) {
		return "", ErrBadName
	}
	return name, nil
}

const userColumns = "u.id, u.name, u.admin, u.disabled, u.storageLimit"

type row interface{ Scan(...any) error }

func scanUser(r row) (User, error) {
	var u User
	err := r.Scan(&u.ID, &u.Name, &u.Admin, &u.Disabled, &u.StorageLimit)
	if errors.Is(err, sql.ErrNoRows) {
		return u, ErrNotFound
	}
	return u, err
}

// SetupNeeded is true while there is no account.
func (a *Accounts) SetupNeeded() (bool, error) {
	var n int
	err := a.db.QueryRow("SELECT count(*) FROM users").Scan(&n)
	return n == 0, err
}

func (a *Accounts) insert(name, hash string, admin bool, onlyFirst bool) (User, error) {
	u := User{ID: store.NewID(), Name: name, Admin: admin}
	query := "INSERT INTO users(id, name, hash, admin, saveKey, created) SELECT ?,?,?,?,?,?"
	if onlyFirst {
		query += " WHERE NOT EXISTS (SELECT 1 FROM users)"
	}
	result, err := a.db.Exec(query, u.ID, u.Name, hash, u.Admin, secret(), time.Now().Unix())
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return User{}, ErrNameTaken
		}
		return User{}, err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return User{}, ErrSetupDone
	}
	return u, nil
}

func newAccount(name, password string) (string, string, error) {
	name, err := validName(name)
	if err != nil {
		return "", "", err
	}
	hash, err := hashPassword(password)
	return name, hash, err
}

// Setup creates the first account, the administrator.
func (a *Accounts) Setup(name, password string) (User, error) {
	name, hash, err := newAccount(name, password)
	if err != nil {
		return User{}, err
	}
	return a.insert(name, hash, true, true)
}

// Login checks a password; address is the client's IP for the attempt limit.
func (a *Accounts) Login(name, password, address string) (User, error) {
	name = strings.TrimSpace(name)
	byName, byAddress := "n:"+strings.ToLower(name), "a:"+address
	if !a.limit.take(byName, 10) || !a.limit.take(byAddress, 50) {
		return User{}, ErrTooMany
	}
	var u User
	var hash string
	err := a.db.QueryRow("SELECT "+userColumns+", u.hash FROM users u WHERE name = ?", name).
		Scan(&u.ID, &u.Name, &u.Admin, &u.Disabled, &u.StorageLimit, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		verifyPassword(unknownUserHash(), password) // take as long as for a real name
		return User{}, ErrWrongPassword
	}
	if err != nil {
		return User{}, err
	}
	if !verifyPassword(hash, password) || u.Disabled {
		return User{}, ErrWrongPassword
	}
	a.limit.forget(byName)
	a.limit.giveBack(byAddress)
	return u, nil
}

const sessionLife = 90 * 24 * time.Hour

// NewSession returns the value of the login cookie.
func (a *Accounts) NewSession(user string) (string, time.Time, error) {
	token, expires := secret(), time.Now().Add(sessionLife)
	if _, err := a.db.Exec("DELETE FROM sessions WHERE expires < ?", time.Now().Unix()); err != nil {
		return "", expires, err
	}
	_, err := a.db.Exec("INSERT INTO sessions VALUES(?,?,?)", digest(token), user, expires.Unix())
	return token, expires, err
}

func (a *Accounts) SessionUser(token string) (User, error) {
	return scanUser(a.db.QueryRow("SELECT "+userColumns+` FROM sessions s JOIN users u ON u.id = s.user
		WHERE s.hash = ? AND s.expires > ? AND u.disabled = 0`, digest(token), time.Now().Unix()))
}

func (a *Accounts) EndSession(token string) error {
	a.Lock(token)
	_, err := a.db.Exec("DELETE FROM sessions WHERE hash = ?", digest(token))
	return err
}

// ChangePassword also ends every other session of the user.
func (a *Accounts) ChangePassword(user User, old, new, keepSession string) error {
	if _, err := a.Login(user.Name, old, "password-change"); err != nil {
		return err
	}
	hash, err := hashPassword(new)
	if err != nil {
		return err
	}
	if _, err := a.db.Exec("UPDATE users SET hash = ? WHERE id = ?", hash, user.ID); err != nil {
		return err
	}
	_, err = a.db.Exec("DELETE FROM sessions WHERE user = ? AND hash != ?", user.ID, digest(keepSession))
	return err
}

type Token struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Token   string    `json:"token,omitempty"`
	Created time.Time `json:"created"`
}

func (a *Accounts) NewToken(user, name string) (Token, error) {
	name, err := validName(name)
	if err != nil {
		return Token{}, err
	}
	t := Token{ID: store.NewID(), Name: name, Token: "kpt_" + secret(), Created: time.Now().UTC().Truncate(time.Second)}
	_, err = a.db.Exec("INSERT INTO tokens VALUES(?,?,?,?,?)", t.ID, user, t.Name, digest(t.Token), t.Created.Unix())
	return t, err
}

func (a *Accounts) Tokens(user string) ([]Token, error) {
	rows, err := a.db.Query("SELECT id, name, created FROM tokens WHERE user = ? ORDER BY created", user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Token{}
	for rows.Next() {
		var t Token
		var created int64
		if err := rows.Scan(&t.ID, &t.Name, &created); err != nil {
			return nil, err
		}
		t.Created = time.Unix(created, 0).UTC()
		out = append(out, t)
	}
	return out, rows.Err()
}

func (a *Accounts) DeleteToken(user, id string) error {
	result, err := a.db.Exec("DELETE FROM tokens WHERE id = ? AND user = ?", id, user)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (a *Accounts) TokenUser(token string) (User, error) {
	return scanUser(a.db.QueryRow("SELECT "+userColumns+` FROM tokens t JOIN users u ON u.id = t.user
		WHERE t.hash = ? AND u.disabled = 0`, digest(token)))
}

const inviteLife = 7 * 24 * time.Hour

func (a *Accounts) NewInvite() (string, time.Time, error) {
	code, expires := secret(), time.Now().Add(inviteLife).UTC().Truncate(time.Second)
	_, err := a.db.Exec("INSERT INTO invites VALUES(?,?)", digest(code), expires.Unix())
	return code, expires, err
}

func (a *Accounts) CheckInvite(code string) error {
	var n int
	err := a.db.QueryRow("SELECT count(*) FROM invites WHERE hash = ? AND expires > ?", digest(code), time.Now().Unix()).Scan(&n)
	if err == nil && n == 0 {
		return ErrBadInvite
	}
	return err
}

// AcceptInvite creates an account; an invite works once.
func (a *Accounts) AcceptInvite(code, name, password string) (User, error) {
	if err := a.CheckInvite(code); err != nil {
		return User{}, err
	}
	name, hash, err := newAccount(name, password)
	if err != nil {
		return User{}, err
	}
	result, err := a.db.Exec("DELETE FROM invites WHERE hash = ? AND expires > ?", digest(code), time.Now().Unix())
	if err != nil {
		return User{}, err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return User{}, ErrBadInvite
	}
	u, err := a.insert(name, hash, false, false)
	if errors.Is(err, ErrNameTaken) {
		// give the invite back so another name can be tried
		if _, restore := a.db.Exec("INSERT INTO invites VALUES(?,?)", digest(code), time.Now().Add(inviteLife).Unix()); restore != nil {
			return User{}, restore
		}
	}
	return u, err
}

func (a *Accounts) User(id string) (User, error) {
	return scanUser(a.db.QueryRow("SELECT "+userColumns+" FROM users u WHERE id = ?", id))
}

func (a *Accounts) Users() ([]User, error) {
	rows, err := a.db.Query("SELECT " + userColumns + " FROM users u ORDER BY created, name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (a *Accounts) UpdateUser(id string, storageLimit *int64, disabled *bool) (User, error) {
	u, err := a.User(id)
	if err != nil {
		return u, err
	}
	if storageLimit != nil {
		u.StorageLimit = max(*storageLimit, 0)
	}
	if disabled != nil {
		u.Disabled = *disabled
	}
	_, err = a.db.Exec("UPDATE users SET storageLimit = ?, disabled = ? WHERE id = ?", u.StorageLimit, u.Disabled, id)
	return u, err
}

// SaveKey belongs to the "Save to KeepIt" bookmark and can only add pages.
func (a *Accounts) SaveKey(user string) (string, error) {
	var key string
	err := a.db.QueryRow("SELECT saveKey FROM users WHERE id = ?", user).Scan(&key)
	return key, err
}

func (a *Accounts) NewSaveKey(user string) (string, error) {
	key := secret()
	_, err := a.db.Exec("UPDATE users SET saveKey = ? WHERE id = ?", key, user)
	return key, err
}

func (a *Accounts) SaveKeyUser(key string) (User, error) {
	return scanUser(a.db.QueryRow("SELECT "+userColumns+" FROM users u WHERE saveKey = ? AND disabled = 0", key))
}
