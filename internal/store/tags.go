package store

import (
	"errors"
	"slices"
)

var ErrBadTag = errors.New("That is not a usable tag name.")

// RenameTag renames a tag on all of a user's items, merging with an existing
// name. An empty new name deletes the tag. The old name counts as removed, so
// automatic tagging does not bring it back.
func (s *Store) RenameTag(user, old, new string) error {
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
			tags := slices.DeleteFunc(slices.Clone(it.Tags), func(t string) bool { return t == old })
			if target != "" {
				tags = append(tags, target)
			}
			it.EditTags(tags)
			return nil
		})
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	return nil
}
