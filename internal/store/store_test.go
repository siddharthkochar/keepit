package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const user = "01JAAAAAAAAAAAAAAAAAAAAAAA"

func open(t *testing.T, data, config string, fresh bool) *Store {
	t.Helper()
	s, err := Open(data, config, fresh)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func fresh(t *testing.T) (*Store, string, string) {
	root := t.TempDir()
	data, config := filepath.Join(root, "data"), filepath.Join(root, "config")
	os.MkdirAll(config, 0o700)
	return open(t, data, config, true), data, config
}

func addMedia(t *testing.T, it *Item, key, content string) string {
	t.Helper()
	id := it.NewMediaID()
	m := Media{ID: id, File: id + "-a.jpg", Name: "a.jpg", Type: "image", Mime: "image/jpeg", Size: int64(len(content)), Key: key, Hash: content}
	if err := os.WriteFile(MediaPath(it, m), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	it.Media = append(it.Media, m)
	return id
}

// edited makes an item that a user has changed in every protected way.
func edited(t *testing.T, s *Store) *Item {
	t.Helper()
	it := &Item{User: user, URL: "https://example.com/a?utm_source=x", Site: "example.com"}
	if err := s.Create(it); err != nil {
		t.Fatal(err)
	}
	_, err := s.Update(user, it.ID, func(it *Item) error {
		it.ApplyText("Fetched title", "Fetched text", false)
		it.AddTags([]string{"article", "news"})
		addMedia(t, it, "image:one", "one")
		addMedia(t, it, "image:two", "two")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	it, err = s.Update(user, it.ID, func(it *Item) error {
		it.EditTitle(`My "title": café <b>`)
		it.EditTags([]string{"article", "Mine Own"})
		it.RemoveMedia("m1", time.Now().UTC().Truncate(time.Second))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return it
}

// fetchAgain does what a later download does.
func fetchAgain(t *testing.T, s *Store, id string) *Item {
	t.Helper()
	it, err := s.Update(user, id, func(it *Item) error {
		it.ApplyText("Other title", "Other text", false)
		it.AddTags([]string{"news", "article"})
		if !it.Has("image:one", "") {
			addMedia(t, it, "image:one", "one")
		}
		if !it.Has("moved-address", "one") {
			t.Error("the same content under a new address would come back")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return it
}

func checkKept(t *testing.T, it *Item) {
	t.Helper()
	if it.Title != `My "title": café <b>` || !it.State.Edited["title"] {
		t.Errorf("title lost: %q %v", it.Title, it.State.Edited)
	}
	if it.Text != "Other text" {
		t.Errorf("unedited text should follow the site, got %q", it.Text)
	}
	if slices.Contains(it.Tags, "news") || !slices.Contains(it.Tags, "mine-own") || !slices.Contains(it.State.RemovedTags, "news") {
		t.Errorf("tags %v removed %v", it.Tags, it.State.RemovedTags)
	}
	if len(it.Media) != 1 || it.Media[0].ID != "m2" || len(it.State.Removed) != 1 {
		t.Errorf("media %v removed %v", it.Media, it.State.Removed)
	}
}

func asJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestRebuildKeepsEditsRemovalsAndTrash(t *testing.T) {
	s, data, config := fresh(t)
	it := edited(t, s)
	if _, err := s.Trash(user, it.ID); err != nil {
		t.Fatal(err)
	}
	before, total, err := s.List(user, Filter{Trash: true}, 0, 10)
	if err != nil || total != 1 {
		t.Fatal(total, err)
	}
	stateBefore, _ := s.Get(user, it.ID)
	s.Close()
	for _, name := range []string{"index.db", "index.db-wal", "index.db-shm"} {
		os.Remove(filepath.Join(config, name))
	}

	s = open(t, data, config, false)
	after, total, err := s.List(user, Filter{Trash: true}, 0, 10)
	if err != nil || total != 1 {
		t.Fatal("after rebuild:", total, err)
	}
	if asJSON(before) != asJSON(after) {
		t.Errorf("list differs\n%s\n%s", asJSON(before), asJSON(after))
	}
	again, err := s.Get(user, it.ID)
	if err != nil {
		t.Fatal(err)
	}
	if asJSON(again.State) != asJSON(stateBefore.State) || again.State.TrashedAt == nil {
		t.Errorf("state differs\n%s\n%s", asJSON(stateBefore.State), asJSON(again.State))
	}
	if _, err := s.Restore(user, it.ID); err != nil {
		t.Fatal(err)
	}
	checkKept(t, fetchAgain(t, s, it.ID))
}

func TestOldVersionIsRefused(t *testing.T) {
	s, _, _ := fresh(t)
	it := edited(t, s)
	patch := func(version int, title string) (*Item, error) {
		return s.Update(user, it.ID, func(it *Item) error {
			if it.State.Version != version {
				return ErrStale
			}
			it.EditTitle(title)
			return nil
		})
	}
	first, err := patch(it.State.Version, "one")
	if err != nil {
		t.Fatal(err)
	}
	current, err := patch(it.State.Version, "two")
	if !errors.Is(err, ErrStale) || current.Title != "one" || current.State.Version != first.State.Version {
		t.Fatal(err, current)
	}
}

func TestJobStateDoesNotChangeVersion(t *testing.T) {
	s, _, _ := fresh(t)
	it := edited(t, s)
	version := it.State.Version
	it, err := s.Update(user, it.ID, func(it *Item) error { it.SetPart("video", Running, ""); return nil })
	if err != nil || it.State.Version != version {
		t.Fatal(err, it.State.Version, version)
	}
}

func TestMissingDriveIsRefused(t *testing.T) {
	s, data, config := fresh(t)
	it := edited(t, s)
	if err := os.Rename(data, data+".gone"); err != nil {
		t.Fatal(err)
	}
	if err := s.Check(); !errors.Is(err, ErrNoDrive) {
		t.Error("check:", err)
	}
	if err := s.Create(&Item{User: user}); !errors.Is(err, ErrNoDrive) {
		t.Error("create:", err)
	}
	if _, err := s.Update(user, it.ID, func(*Item) error { return nil }); !errors.Is(err, ErrNoDrive) {
		t.Error("update:", err)
	}
	if _, err := os.Stat(data); err == nil {
		t.Error("the data folder was recreated")
	}
	s.Close()
	if _, err := Open(data, config, false); !errors.Is(err, ErrNoDrive) {
		t.Error("start without drive:", err)
	}
}

func TestHandEditsAreAdoptedAsUserEdits(t *testing.T) {
	s, _, _ := fresh(t)
	it := edited(t, s)
	path := filepath.Join(it.Dir(), "item.md")
	content, _ := os.ReadFile(path)
	lines := strings.Split(string(content), "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, "tags:") {
			lines[i] = "tags: [mine-own, handmade]"
		}
	}
	changed := strings.Replace(strings.Join(lines, "\n"), "Fetched text", "Typed by hand", 1)
	os.WriteFile(path, []byte(changed), 0o600)
	if _, err := s.Rescan(""); err != nil {
		t.Fatal(err)
	}
	again, err := s.Get(user, it.ID)
	if err != nil {
		t.Fatal(err)
	}
	if again.Text != "Typed by hand" || !again.State.Edited["text"] || again.State.Version <= it.State.Version {
		t.Error(again.Text, again.State.Edited, again.State.Version)
	}
	if !slices.Contains(again.State.RemovedTags, "article") || !slices.Contains(again.Tags, "handmade") {
		t.Error(again.Tags, again.State.RemovedTags)
	}
}

func TestPurgeAfterThirtyDays(t *testing.T) {
	s, _, _ := fresh(t)
	it := edited(t, s)
	removed := it.State.Removed[0]
	path := filepath.Join(it.Dir(), "media", removed.File)
	if err := s.Purge(time.Now().Add(29 * 24 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("purged too early")
	}
	if err := s.Purge(time.Now().Add(31 * 24 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	again, _ := s.Get(user, it.ID)
	if _, err := os.Stat(path); err == nil || !again.State.Removed[0].Purged || !again.Has("image:one", "") {
		t.Fatal("file kept or record lost")
	}
	s.Trash(user, it.ID)
	if err := s.Purge(time.Now().Add(31 * 24 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(user, it.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("trashed item kept", err)
	}
}

func TestOtherUserSeesNothing(t *testing.T) {
	s, _, _ := fresh(t)
	it := edited(t, s)
	other := "01JBBBBBBBBBBBBBBBBBBBBBBB"
	if _, err := s.Get(other, it.ID); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
	if err := s.Delete(other, it.ID); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
	if _, total, _ := s.List(other, Filter{}, 0, 10); total != 0 {
		t.Error("listed")
	}
	if tags, _ := s.Tags(other, NotHidden); len(tags) != 0 {
		t.Error("tags", tags)
	}
}

func TestSafeNamesAndURLs(t *testing.T) {
	for in, want := range map[string]string{`a<b>:c?.jpg`: "a_b__c_.jpg", "../../etc/passwd": ".._.._etc_passwd", "trailing. ": "trailing", "": "file"} {
		if got := SafeName(in); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
	if got := SafeName(strings.Repeat("é", 300) + ".png"); len(got) > 100 || !strings.HasSuffix(got, ".png") {
		t.Error("long name", len(got), got)
	}
	for _, bad := range []string{"-x", "--exec=id", "file:///etc/passwd", "ftp://a.example/x", "http://", "http://-a/", "javascript:alert(1)", "http://a.example/a b"} {
		if _, err := ParseURL(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	same := [][2]string{{"https://youtu.be/abc123", "https://www.youtube.com/watch?v=abc123&si=1"},
		{"https://twitter.com/A/status/5?s=20", "https://x.com/a/status/5"}}
	for _, pair := range same {
		a, _ := ParseURL(pair[0])
		b, _ := ParseURL(pair[1])
		if URLKey(a) != URLKey(b) {
			t.Errorf("%s != %s", URLKey(a), URLKey(b))
		}
	}
}

func TestUndoPutsMediaBack(t *testing.T) {
	it := &Item{Media: []Media{{ID: "m1"}, {ID: "m2"}, {ID: "m3"}}}
	it.RemoveMedia("m2", time.Now())
	if !it.RestoreMedia("m2") || it.Media[1].ID != "m2" || len(it.Media) != 3 {
		t.Fatal(it.Media)
	}
	it.RemoveMedia("m3", time.Now())
	it.RemoveMedia("m1", time.Now())
	if !it.RestoreMedia("m3") || it.Media[1].ID != "m3" {
		t.Fatal("the place no longer exists: it goes last", it.Media)
	}
}
