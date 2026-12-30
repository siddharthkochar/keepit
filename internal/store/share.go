package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// Sharing: what another person may see, and the owner's answers about tags that
// were not their own. Every doubtful case is "not shared".

var ErrHidden = errors.New("Private items cannot be shared.")

// Grant is what one owner shares with one person. Accounts that are turned off
// are in no grant.
type Grant struct {
	Owner       string
	Items, Tags []string
}

func marks(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }

func anys(values []string) []any {
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = v
	}
	return out
}

// sharedRule is the one rule about what a person may see, as an SQL condition on
// items. The list, the item, its files and "shared with" all use it.
func (s *Store) sharedRule(person string) (string, []any) {
	rule, args := "(0", []any{}
	for _, g := range s.Grants(person) {
		if g.Owner == person {
			continue
		}
		hidden, more := s.hiddenRule(g.Owner)
		rule += " OR (user = ? AND trashed = 0 AND NOT " + hidden + " AND (id IN (" + marks(len(g.Items)) + ")" +
			" OR id IN (SELECT t.id FROM item_tags t JOIN item_tagstate o ON o.id = t.id AND o.tag = t.tag" +
			" WHERE o.state = 'own' AND t.user = ? AND t.tag IN (" + marks(len(g.Tags)) + "))))"
		args = append(append(args, g.Owner), more...)
		args = append(append(args, anys(g.Items)...), g.Owner)
		args = append(args, anys(g.Tags)...)
	}
	return rule + ")", args
}

// SharedOwner is the owner of an item this person may see, and ErrNotFound for
// every other item.
func (s *Store) SharedOwner(person, id string) (string, error) {
	rule, args := s.sharedRule(person)
	var owner string
	err := s.db.QueryRow("SELECT user FROM items WHERE id = ? AND "+rule, append([]any{id}, args...)...).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return owner, err
}

// Shared reads another person's item. It is checked again after reading, because
// reading may take in a change made by hand.
func (s *Store) Shared(person, id string) (*Item, error) {
	owner, err := s.SharedOwner(person, id)
	if err != nil {
		return nil, err
	}
	it, err := s.Get(owner, id)
	if err != nil {
		return nil, err
	}
	if _, err := s.SharedOwner(person, id); err != nil {
		return nil, err
	}
	return it, nil
}

// Owned is a list entry of someone else's item.
type Owned struct {
	Owner string
	View  View
}

// SharedList is one page of what others share with a person, newest first; from
// limits it to one owner.
func (s *Store) SharedList(person, from string, offset, limit int) ([]Owned, int, error) {
	where, args := s.sharedRule(person)
	if from != "" {
		where, args = where+" AND user = ?", append(args, from)
	}
	var total int
	if err := s.db.QueryRow("SELECT count(*) FROM items WHERE "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query("SELECT user, doc FROM items WHERE "+where+" ORDER BY created DESC, id DESC LIMIT ? OFFSET ?",
		append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Owned{}
	for rows.Next() {
		var o Owned
		var doc string
		if err := rows.Scan(&o.Owner, &doc); err != nil {
			return nil, 0, err
		}
		if err := json.Unmarshal([]byte(doc), &o.View); err != nil {
			return nil, 0, err
		}
		out = append(out, o)
	}
	return out, total, rows.Err()
}

// SharedOwners are those who have something a person may see.
func (s *Store) SharedOwners(person string) ([]string, error) {
	rule, args := s.sharedRule(person)
	return s.strings("SELECT DISTINCT user FROM items WHERE "+rule, args...)
}

// SharedTags are the tags through which an owner's item is shared with a person.
func (s *Store) SharedTags(person, owner, id string) ([]string, error) {
	out := []string{}
	for _, g := range s.Grants(person) {
		if g.Owner != owner {
			continue
		}
		found, err := s.strings("SELECT tag FROM item_tagstate WHERE id = ? AND user = ? AND state = 'own' AND tag IN ("+
			marks(len(g.Tags))+") ORDER BY tag", append([]any{id, owner}, anys(g.Tags)...)...)
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
	}
	return out, nil
}

func (s *Store) strings(query string, args ...any) ([]string, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Answered are the tags of an item the owner has said Yes or No about.
func (s *Store) Answered(id string) ([]string, error) {
	return s.strings("SELECT tag FROM item_tagstate WHERE id = ?", id)
}

// Waiting is one page of the items that have one of these tags without an answer,
// never hidden or trashed ones.
func (s *Store) Waiting(user string, tags []string, offset, limit int) ([]View, int, error) {
	where, args := s.where(user, Filter{})
	where += " AND id IN (SELECT t.id FROM item_tags t WHERE t.user = ? AND t.tag IN (" + marks(len(tags)) + ")" +
		" AND NOT EXISTS (SELECT 1 FROM item_tagstate o WHERE o.id = t.id AND o.tag = t.tag))"
	args = append(append(args, user), anys(tags)...)
	var total int
	if err := s.db.QueryRow("SELECT count(*) FROM items WHERE "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	views, err := scanDocs(s.db.Query("SELECT doc FROM items WHERE "+where+" ORDER BY created DESC, id DESC LIMIT ? OFFSET ?",
		append(args, limit, offset)...))
	return views, total, err
}

// Post names one item in the preview of a tag's sharing.
type Post struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	No    bool   `json:"no,omitempty"`
}

// TagPosts splits the items of a tag into those a share of it gives and those
// that wait. Hidden and trashed items are in neither.
func (s *Store) TagPosts(user, tag string) (shared, waiting []Post, err error) {
	where, args := s.where(user, Filter{Tag: tag})
	rows, err := s.db.Query("SELECT doc, coalesce((SELECT state FROM item_tagstate o WHERE o.id = items.id AND o.tag = ?), '')"+
		" FROM items WHERE "+where+" ORDER BY created DESC, id DESC", append([]any{tag}, args...)...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	shared, waiting = []Post{}, []Post{}
	for rows.Next() {
		var doc, state string
		var v View
		if err := rows.Scan(&doc, &state); err != nil {
			return nil, nil, err
		}
		if err := json.Unmarshal([]byte(doc), &v); err != nil {
			return nil, nil, err
		}
		post := Post{ID: v.ID, Title: v.Title, No: state == "no"}
		if state == "own" {
			shared = append(shared, post)
			continue
		}
		waiting = append(waiting, post)
	}
	return shared, waiting, rows.Err()
}

// Answer records the owner's Yes or No to sharing a tag of an item. It is not an
// edit, so the version stays.
func (s *Store) Answer(user, id, tag string, yes bool) (*Item, error) {
	return s.Update(user, id, func(it *Item) error {
		if !slices.Contains(it.Tags, tag) {
			return nil
		}
		if !yes {
			it.State.OwnTags = slices.DeleteFunc(it.State.OwnTags, func(t string) bool { return t == tag })
			if !slices.Contains(it.State.NotShared, tag) {
				it.State.NotShared = append(it.State.NotShared, tag)
			}
			return nil
		}
		if s.IsHidden(user, it.State.Private, it.Tags) {
			return ErrHidden
		}
		if it.State.TrashedAt == nil {
			it.own(tag)
		}
		return nil
	})
}
