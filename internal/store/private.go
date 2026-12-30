package store

import (
	"slices"
	"strings"
)

// An item is hidden when it is marked private itself or has a private tag.

// Show says which items a list may hold. The zero value leaves hidden ones out.
type Show int

const (
	NotHidden Show = iota
	OnlyHidden
	Everything
)

// hiddenRule is an SQL condition on items that is true for hidden ones.
func (s *Store) hiddenRule(user string) (string, []any) {
	rule, args := "(id IN (SELECT id FROM item_private)", []any{}
	if tags := s.PrivateTags(user); len(tags) > 0 {
		rule += " OR id IN (SELECT id FROM item_tags WHERE user = ? AND tag IN (?" + strings.Repeat(",?", len(tags)-1) + "))"
		args = append(args, user)
		for _, tag := range tags {
			args = append(args, tag)
		}
	}
	return rule + ")", args
}

// Hidden is false for an item that does not exist.
func (s *Store) Hidden(user, id string) (bool, error) {
	rule, args := s.hiddenRule(user)
	var n int
	err := s.db.QueryRow("SELECT count(*) FROM items WHERE id = ? AND user = ? AND "+rule, append([]any{id, user}, args...)...).Scan(&n)
	return n > 0, err
}

// IsHidden answers the same from an item's own mark and tags.
func (s *Store) IsHidden(user string, private bool, tags []string) bool {
	return private || slices.ContainsFunc(s.PrivateTags(user), func(t string) bool { return slices.Contains(tags, t) })
}

func (s *Store) SetPrivate(user, id string, on bool) (*Item, error) {
	return s.Update(user, id, func(it *Item) error {
		it.State.Private = on
		return nil
	})
}

// SetPrivateByTag marks every item with this tag, so that it stays hidden without the tag.
func (s *Store) SetPrivateByTag(user, tag string) error {
	refs, err := s.ids("SELECT user, id FROM item_tags WHERE user = ? AND tag = ?", user, tag)
	if err != nil {
		return err
	}
	for _, ref := range refs {
		if _, err := s.SetPrivate(ref.User, ref.ID, true); err != nil && err != ErrNotFound {
			return err
		}
	}
	return nil
}
