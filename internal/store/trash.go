package store

import (
	"errors"
	"os"
	"path/filepath"
	"time"
)

// Retention is how long trashed items and removed media can be brought back.
const Retention = 30 * 24 * time.Hour

var ErrNotTrashed = errors.New("Move the item to Trash first.")

func (s *Store) Trash(user, id string) (*Item, error) {
	return s.Update(user, id, func(it *Item) error {
		if it.State.TrashedAt == nil {
			now := time.Now().UTC().Truncate(time.Second)
			it.State.TrashedAt = &now
		}
		return nil
	})
}

func (s *Store) Restore(user, id string) (*Item, error) {
	return s.Update(user, id, func(it *Item) error {
		it.State.TrashedAt = nil
		return nil
	})
}

// DeleteForever removes an item that is already in Trash.
func (s *Store) DeleteForever(user, id string) error {
	it, err := s.Get(user, id)
	if err != nil {
		return err
	}
	if it.State.TrashedAt == nil {
		return ErrNotTrashed
	}
	return s.Delete(user, id)
}

func (s *Store) EmptyTrash(user string, show Show) error {
	where, args := s.where(user, Filter{Trash: true, Show: show})
	ids, err := s.ids("SELECT user, id FROM items WHERE "+where, args...)
	if err != nil {
		return err
	}
	for _, ref := range ids {
		if err := s.Delete(ref.User, ref.ID); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	return nil
}

// Purge deletes what has been in Trash, or removed from an item, for too long.
func (s *Store) Purge(now time.Time) error {
	limit := now.Add(-Retention)
	old, err := s.ids("SELECT user, id FROM items WHERE trashed > 0 AND trashed < ?", limit.UnixMilli())
	if err != nil {
		return err
	}
	for _, ref := range old {
		if err := s.Delete(ref.User, ref.ID); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	removed, err := s.ids("SELECT user, id FROM items WHERE purgeAt > 0 AND purgeAt < ?", limit.UnixMilli())
	if err != nil {
		return err
	}
	for _, ref := range removed {
		_, err := s.Update(ref.User, ref.ID, func(it *Item) error {
			for i := range it.State.Removed {
				r := &it.State.Removed[i]
				if r.Purged || !r.At.Before(limit) {
					continue
				}
				for _, path := range []string{filepath.Join(it.dir, "media", r.File), ThumbPath(it, r.ID)} {
					if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
						return err
					}
				}
				// The record stays, so that "Fetch again" does not bring the file back.
				r.Purged = true
			}
			return nil
		})
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	return nil
}

// MediaPath and ThumbPath are the files of one media entry.
func MediaPath(it *Item, m Media) string { return filepath.Join(it.dir, "media", m.File) }

func ThumbPath(it *Item, mediaID string) string {
	return filepath.Join(it.dir, "thumbs", mediaID+".jpg")
}
