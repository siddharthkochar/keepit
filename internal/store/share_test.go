package store

import (
	"errors"
	"slices"
	"testing"
)

const friend = "01JBBBBBBBBBBBBBBBBBBBBBBB"

func TestOwnTagsAndTheOneRule(t *testing.T) {
	s, _, _ := fresh(t)
	grant := []Grant{{Owner: user, Tags: []string{"a", "b"}}}
	s.Grants = func(person string) []Grant {
		if person == friend {
			return grant
		}
		return nil
	}
	it := &Item{User: user, Title: "x", Tags: []string{"a"}}
	it.OwnAll()
	if err := s.Create(it); err != nil {
		t.Fatal(err)
	}
	change := func(f func(it *Item)) *Item {
		t.Helper()
		out, err := s.Update(user, it.ID, func(it *Item) error { f(it); return nil })
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	sees := func(want bool) {
		t.Helper()
		_, err := s.Shared(friend, it.ID)
		if want && err != nil || !want && !errors.Is(err, ErrNotFound) {
			t.Error("shared:", err, "want", want)
		}
		if _, total, err := s.SharedList(friend, "", 0, 10); err != nil || (total == 1) != want {
			t.Error("list:", total, err)
		}
	}
	sees(true)
	change(func(it *Item) { it.EditTags(nil) })
	sees(false)
	got := change(func(it *Item) { it.AddTags([]string{"b"}) })
	if len(got.State.OwnTags) != 0 {
		t.Error("own after removal and an automatic tag:", got.State.OwnTags)
	}
	sees(false)
	change(func(it *Item) { it.EditTags([]string{"b"}) }) // kept, so nothing changes
	sees(false)
	if _, err := s.Answer(user, it.ID, "b", true); err != nil {
		t.Fatal(err)
	}
	sees(true)

	// an older program writes the tags again and does not know the state table
	if _, err := s.db.Exec("DELETE FROM item_tags WHERE id = ?", it.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("INSERT INTO item_tags VALUES(?,?,?)", it.ID, user, "b"); err != nil {
		t.Fatal(err)
	}
	if answered, err := s.Answered(it.ID); err != nil || len(answered) != 0 {
		t.Error("a stale answer stayed:", answered, err)
	}
	sees(false)

	got = change(func(it *Item) { it.State.OwnTags, it.State.NotShared = []string{"b", "gone"}, []string{"b"} })
	if !slices.Equal(got.State.OwnTags, []string{"b"}) {
		t.Error("tags the item does not have are kept:", got.State.OwnTags)
	}
	sees(false) // in both lists: No wins

	grant = []Grant{{Owner: user, Items: []string{it.ID}}}
	sees(true)
	if _, err := s.Trash(user, it.ID); err != nil {
		t.Fatal(err)
	}
	sees(false)
}

func TestAnOldIndexOpens(t *testing.T) {
	s, data, config := fresh(t)
	it := &Item{User: user, Title: "x", Tags: []string{"a"}}
	it.OwnAll()
	if err := s.Create(it); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("DROP TRIGGER item_tagstate_end; DROP TABLE item_tagstate"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s = open(t, data, config, false)
	s.Grants = func(string) []Grant { return []Grant{{Owner: user, Tags: []string{"a"}}} }
	if _, err := s.SharedOwner(friend, it.ID); !errors.Is(err, ErrNotFound) {
		t.Error("an old index shares:", err)
	}
	if _, err := s.Update(user, it.ID, func(it *Item) error { it.EditTitle("y"); return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SharedOwner(friend, it.ID); err != nil {
		t.Error("after the next save:", err)
	}
}
