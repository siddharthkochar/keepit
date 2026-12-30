package accounts

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
)

// The private screen: a PIN, the tags that hide their items, and which sessions
// have it open now.

var (
	ErrWrongPin = errors.New("The PIN is wrong.")
	ErrBadPin   = errors.New("Choose a PIN of 4 to 12 digits.")
	ErrNoPin    = errors.New("Choose a PIN for your private items first.")
)

// UnlockLife is how long the private screen stays open without use.
const UnlockLife = 15 * time.Minute

type privacy struct {
	Pin  string   `json:"pin"` // hash
	Tags []string `json:"tags"`
}

type unlock struct {
	user  string
	until time.Time
}

type private struct {
	mu    sync.RWMutex
	users map[string]privacy
	// open is only in memory: a restart locks everything.
	open map[string]unlock
}

const privateKey = "private."

func (a *Accounts) loadPrivate() error {
	a.private.users, a.private.open = map[string]privacy{}, map[string]unlock{}
	rows, err := a.db.Query("SELECT key FROM settings")
	if err != nil {
		return err
	}
	defer rows.Close()
	var users []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return err
		}
		if user, ok := strings.CutPrefix(key, privateKey); ok {
			users = append(users, user)
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, user := range users {
		var p privacy
		if err := a.Value(privateKey+user, &p); err != nil {
			return err
		}
		a.private.users[user] = p
	}
	return nil
}

// changePrivate writes first, so that memory never says more than the database.
func (a *Accounts) changePrivate(user string, change func(p *privacy)) error {
	a.private.mu.Lock()
	defer a.private.mu.Unlock()
	p := a.private.users[user]
	p.Tags = slices.Clone(p.Tags)
	change(&p)
	if err := a.SetValue(privateKey+user, p); err != nil {
		return err
	}
	a.private.users[user] = p
	return nil
}

func (a *Accounts) HasPin(user string) bool {
	a.private.mu.RLock()
	defer a.private.mu.RUnlock()
	return a.private.users[user].Pin != ""
}

// PrivateTags must not be changed by the caller.
func (a *Accounts) PrivateTags(user string) []string {
	a.private.mu.RLock()
	defer a.private.mu.RUnlock()
	return a.private.users[user].Tags
}

// SetPrivateTag also ends the shares of a tag that becomes private.
func (a *Accounts) SetPrivateTag(user, tag string, on bool) error {
	if on {
		if err := a.EndShares(user, ShareTag, tag); err != nil {
			return err
		}
	}
	return a.changePrivate(user, func(p *privacy) {
		p.Tags = slices.DeleteFunc(p.Tags, func(t string) bool { return t == tag })
		if on {
			p.Tags = append(p.Tags, tag)
		}
	})
}

// SetPin sets the first PIN, or replaces it with the account password. A new PIN
// locks the private screen everywhere.
func (a *Accounts) SetPin(user User, pin, password string) error {
	if len(pin) < 4 || len(pin) > 12 || strings.Trim(pin, "0123456789") != "" {
		return ErrBadPin
	}
	if a.HasPin(user.ID) {
		if _, err := a.Login(user.Name, password, "pin-change"); err != nil {
			return err
		}
	}
	if err := a.changePrivate(user.ID, func(p *privacy) { p.Pin = hashSecret(pin) }); err != nil {
		return err
	}
	a.limit.forget("p:" + user.ID)
	a.private.mu.Lock()
	defer a.private.mu.Unlock()
	for session, u := range a.private.open {
		if u.user == user.ID {
			delete(a.private.open, session)
		}
	}
	return nil
}

// Unlock opens the private screen for one login session.
func (a *Accounts) Unlock(user, session, pin string) error {
	a.private.mu.RLock()
	hash := a.private.users[user].Pin
	a.private.mu.RUnlock()
	if hash == "" {
		return ErrNoPin
	}
	if !a.limit.take("p:"+user, 5) {
		return ErrTooMany
	}
	if !verifyPassword(hash, pin) {
		return ErrWrongPin
	}
	a.limit.forget("p:" + user)
	a.private.mu.Lock()
	defer a.private.mu.Unlock()
	now := time.Now()
	for key, u := range a.private.open {
		if now.After(u.until) {
			delete(a.private.open, key)
		}
	}
	a.private.open[digest(session)] = unlock{user, now.Add(UnlockLife)}
	return nil
}

func (a *Accounts) Lock(session string) {
	a.private.mu.Lock()
	defer a.private.mu.Unlock()
	delete(a.private.open, digest(session))
}

// Unlocked reports whether this session has the private screen open.
func (a *Accounts) Unlocked(user, session string) bool {
	if session == "" {
		return false
	}
	a.private.mu.RLock()
	defer a.private.mu.RUnlock()
	u, ok := a.private.open[digest(session)]
	return ok && u.user == user && time.Now().Before(u.until)
}

// KeepUnlocked restarts the time of an open private screen.
func (a *Accounts) KeepUnlocked(user, session string) bool {
	if !a.Unlocked(user, session) {
		return false
	}
	a.private.mu.Lock()
	defer a.private.mu.Unlock()
	key := digest(session)
	if _, ok := a.private.open[key]; !ok {
		return false
	}
	a.private.open[key] = unlock{user, time.Now().Add(UnlockLife)}
	return true
}
