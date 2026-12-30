package store

import "errors"

var ErrBadTag = errors.New("That is not a usable tag name.")

// RenameTag renames a tag on all of a user's items, merging with an existing
// name. An empty new name deletes the tag. The old name counts as removed, so
// automatic tagging does not bring it back. free says that the new name is not in
// use, which decides what sharing answers move along (see replaceTag).
func (s *Store) RenameTag(user, old, new string, free bool) error {
	old = NormalTag(old)
	target := NormalTag(new)
	if old == "" || (new != "" && target == "") {
		return ErrBadTag
	}
	if old == target {
		return nil
	}
	refs, err := s.ids("SELECT user, id FROM item_tags WHERE user = ? AND tag = ?", user, old)
	if err != nil {
		return err
	}
	if len(refs) == 0 {
		return ErrNotFound
	}
	for _, ref := range refs {
		_, err := s.Update(ref.User, ref.ID, func(it *Item) error {
			it.replaceTag(old, target, free)
			return nil
		})
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	return nil
}

// HasTag counts items in Trash and hidden ones too.
func (s *Store) HasTag(user, tag string) (bool, error) {
	var n int
	err := s.db.QueryRow("SELECT count(*) FROM item_tags WHERE user = ? AND tag = ?", user, tag).Scan(&n)
	return n > 0, err
}
