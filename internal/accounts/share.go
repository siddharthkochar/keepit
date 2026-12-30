package accounts

import (
	"log"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"keepit/internal/store"
)

// What people share with each other: one item, or every item with a tag.

const (
	ShareItem = "item"
	ShareTag  = "tag"
)

const shareSchema = `CREATE TABLE IF NOT EXISTS shares(owner TEXT NOT NULL, person TEXT NOT NULL, kind TEXT NOT NULL,
 target TEXT NOT NULL, created INTEGER NOT NULL, PRIMARY KEY(owner, person, kind, target));`

// Share is one owner giving one person one item or tag.
type Share struct{ Owner, Person, Kind, Target string }

type shares struct {
	mu  sync.RWMutex
	all map[Share]bool
}

func (a *Accounts) loadShares() error {
	a.shares.all = map[Share]bool{}
	if _, err := a.db.Exec(shareSchema); err != nil {
		return err
	}
	rows, err := a.db.Query("SELECT owner, person, kind, target FROM shares")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var s Share
		if err := rows.Scan(&s.Owner, &s.Person, &s.Kind, &s.Target); err != nil {
			return err
		}
		a.shares.all[s] = true
	}
	return rows.Err()
}

// SetShare writes first, so that memory never says more than the database.
func (a *Accounts) SetShare(s Share, on bool) error {
	a.shares.mu.Lock()
	defer a.shares.mu.Unlock()
	if !on {
		_, err := a.db.Exec("DELETE FROM shares WHERE owner = ? AND person = ? AND kind = ? AND target = ?", s.Owner, s.Person, s.Kind, s.Target)
		if err == nil {
			delete(a.shares.all, s)
		}
		return err
	}
	_, err := a.db.Exec("INSERT OR IGNORE INTO shares VALUES(?,?,?,?,?)", s.Owner, s.Person, s.Kind, s.Target, time.Now().Unix())
	if err == nil {
		a.shares.all[s] = true
	}
	return err
}

// EndShares stops sharing one item or tag with everyone.
func (a *Accounts) EndShares(owner, kind, target string) error {
	a.shares.mu.Lock()
	defer a.shares.mu.Unlock()
	same := func(s Share, _ bool) bool { return s.Owner == owner && s.Kind == kind && s.Target == target }
	found := false
	for s := range a.shares.all {
		found = found || same(s, true)
	}
	if !found {
		return nil
	}
	_, err := a.db.Exec("DELETE FROM shares WHERE owner = ? AND kind = ? AND target = ?", owner, kind, target)
	if err == nil {
		maps.DeleteFunc(a.shares.all, same)
	}
	return err
}

// MoveTagShares follows a tag to a name that was not in use.
func (a *Accounts) MoveTagShares(owner, old, new string) error {
	a.shares.mu.Lock()
	defer a.shares.mu.Unlock()
	if _, err := a.db.Exec("UPDATE shares SET target = ? WHERE owner = ? AND kind = ? AND target = ?", new, owner, ShareTag, old); err != nil {
		return err
	}
	var moved []Share
	for s := range a.shares.all {
		if s.Owner == owner && s.Kind == ShareTag && s.Target == old {
			moved = append(moved, s)
		}
	}
	for _, s := range moved {
		delete(a.shares.all, s)
		s.Target = new
		a.shares.all[s] = true
	}
	return nil
}

func (a *Accounts) findShares(match func(s Share) bool) []Share {
	a.shares.mu.RLock()
	defer a.shares.mu.RUnlock()
	var out []Share
	for s := range a.shares.all {
		if match(s) {
			out = append(out, s)
		}
	}
	return out
}

// TagShared reports whether the tag is shared, with accounts turned off too.
func (a *Accounts) TagShared(owner, tag string) bool {
	return len(a.findShares(func(s Share) bool { return s.Owner == owner && s.Kind == ShareTag && s.Target == tag })) > 0
}

// SharePeople are the ids of everyone the owner shares something with.
func (a *Accounts) SharePeople(owner string) []string {
	var out []string
	for _, s := range a.findShares(func(s Share) bool { return s.Owner == owner }) {
		out = append(out, s.Person)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// active are the accounts that are not turned off. If they cannot be read there
// are none, and so nothing is shared.
func (a *Accounts) active() map[string]User {
	users, err := a.Users()
	if err != nil {
		log.Println("shares:", err)
	}
	out := map[string]User{}
	for _, u := range users {
		if !u.Disabled {
			out[u.ID] = u
		}
	}
	return out
}

func byName(x, y User) int { return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)) }

// Others are the accounts one can share with.
func (a *Accounts) Others(me string) []User {
	users := a.active()
	delete(users, me)
	return slices.SortedFunc(maps.Values(users), byName)
}

// Grants is what others share with a person.
func (a *Accounts) Grants(person string) []store.Grant {
	found := a.findShares(func(s Share) bool { return s.Person == person && s.Owner != person })
	if len(found) == 0 {
		return nil
	}
	users := a.active()
	if _, ok := users[person]; !ok {
		return nil
	}
	owners := map[string]*store.Grant{}
	for _, s := range found {
		if _, ok := users[s.Owner]; !ok {
			continue
		}
		g := owners[s.Owner]
		if g == nil {
			g = &store.Grant{Owner: s.Owner}
			owners[s.Owner] = g
		}
		switch s.Kind {
		case ShareItem:
			g.Items = append(g.Items, s.Target)
		case ShareTag:
			g.Tags = append(g.Tags, s.Target)
		}
	}
	var out []store.Grant
	for _, g := range owners {
		out = append(out, *g)
	}
	return out
}

// SharedTargets lists who has each shared item or tag of an owner, leaving out
// accounts that are turned off.
func (a *Accounts) SharedTargets(owner, kind string) map[string][]User {
	out := map[string][]User{}
	found := a.findShares(func(s Share) bool { return s.Owner == owner && s.Kind == kind })
	if len(found) == 0 {
		return out
	}
	users := a.active()
	for _, s := range found {
		if u, ok := users[s.Person]; ok && s.Person != owner {
			out[s.Target] = append(out[s.Target], u)
		}
	}
	for _, people := range out {
		slices.SortFunc(people, byName)
	}
	return out
}

// SharedWith are the people the owner shares anything with.
func (a *Accounts) SharedWith(owner string) []User {
	ids := a.SharePeople(owner)
	if len(ids) == 0 {
		return nil
	}
	users := a.active()
	var out []User
	for _, id := range ids {
		if u, ok := users[id]; ok && id != owner {
			out = append(out, u)
		}
	}
	slices.SortFunc(out, byName)
	return out
}
