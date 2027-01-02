package jobs

import (
	"errors"
	"os"
	"slices"
	"strings"

	"keepit/internal/markdown"
	"keepit/internal/plugins"
	"keepit/internal/store"
)

var ErrNoAddress = errors.New("This item has no web address.")

var everything = []string{Text, Images, Video, Tags}

// queued marks the parts as waiting.
func queued(it *store.Item, parts []string) {
	for _, p := range parts {
		it.SetPart(p, store.Waiting, "")
	}
}

// existing finds the user's item for an address.
func (m *Manager) existing(user, address string) (*store.Item, string, string, error) {
	u, err := store.ParseURL(address)
	if err != nil {
		return nil, "", "", err
	}
	id, err := m.Store.FindURL(user, store.URLKey(u))
	if err != nil || id == "" {
		return nil, u.String(), store.Site(u), err
	}
	it, err := m.Store.Get(user, id)
	return it, u.String(), store.Site(u), err
}

func (m *Manager) create(user, address, site string) (*store.Item, error) {
	it := &store.Item{User: user, URL: address, Site: site}
	queued(it, everything)
	return it, m.Store.Create(it)
}

// SaveURL records a link and answers at once; downloading happens in the queue.
// The bool is true if the user already had it.
func (m *Manager) SaveURL(user, address string) (*store.Item, bool, error) {
	m.sends.Lock()
	defer m.sends.Unlock()
	it, address, site, err := m.existing(user, address)
	if err != nil || it != nil {
		return it, it != nil, err
	}
	if it, err = m.create(user, address, site); err != nil {
		return nil, false, err
	}
	return it, false, m.enqueue(user, it.ID, Text, Payload{Want: everything})
}

// Import makes an item for a link brought over from another app and queues the
// usual fetch, without the video if that is not wanted. it holds the address,
// title, tags, date and source. An item that is there already keeps
// its title, text, date and files; it only gets the tags it lacks.
func (m *Manager) Import(it *store.Item, note string, video bool) (existed bool, err error) {
	m.sends.Lock()
	defer m.sends.Unlock()
	found, address, site, err := m.existing(it.User, it.URL)
	if err != nil {
		return false, err
	}
	if found != nil {
		_, err := m.Store.Update(it.User, found.ID, func(old *store.Item) error {
			old.AddTags(it.Tags)
			old.State.Sources = append(old.State.Sources, it.State.Sources...)
			return nil
		})
		return true, err
	}
	it.URL, it.Site = address, site
	it.AddNote(note)
	if it.Title != "" {
		it.State.Edited = map[string]bool{"title": true}
	}
	want := everything
	queued(it, want)
	if !video {
		want = []string{Text, Images, Tags}
		it.SetPart(Video, store.None, "")
	}
	if err := m.Store.Create(it); err != nil {
		return false, err
	}
	return false, m.enqueue(it.User, it.ID, Text, Payload{Want: want})
}

// SaveNote makes an item without an address.
func (m *Manager) SaveNote(user, title, text string, tags []string) (*store.Item, error) {
	it := &store.Item{User: user, Title: title, Text: text, Tags: tags}
	it.SetPart(Tags, store.Waiting, "")
	it.OwnAll()
	if title != "" {
		it.State.Edited = map[string]bool{"title": true}
	}
	if err := m.Store.Create(it); err != nil {
		return nil, err
	}
	return it, m.Retag(user, it.ID)
}

// Retag brings the automatic tags up to date.
func (m *Manager) Retag(user, item string) error {
	_, err := m.Store.Update(user, item, func(it *store.Item) error {
		it.SetPart(Tags, store.Waiting, "")
		return nil
	})
	if err != nil {
		return err
	}
	return m.enqueue(user, item, Tags, Payload{})
}

// Clip saves a page as the user's browser shows it. A known address gets its
// missing parts filled in; the user's edits stay.
func (m *Manager) Clip(user, address, title, page string) (*store.Item, bool, error) {
	m.sends.Lock()
	defer m.sends.Unlock()
	it, address, site, err := m.existing(user, address)
	if err != nil {
		return nil, false, err
	}
	existed := it != nil
	if !existed {
		if it, err = m.create(user, address, site); err != nil {
			return nil, false, err
		}
	}
	path := m.clipPath(it.ID)
	if err := store.WriteAtomic(path, []byte(page)); err != nil {
		return nil, existed, err
	}
	// what is already saved well is kept
	keep := it.State.Parts[Text].State == store.Done
	it, err = m.Store.Update(user, it.ID, func(it *store.Item) error {
		it.SetPart(Text, store.Waiting, "")
		return nil
	})
	if err != nil {
		return nil, existed, err
	}
	title = strings.TrimSpace(markdown.Clean(title))
	return it, existed, m.enqueue(user, it.ID, Text, Payload{Want: everything, Clip: path, Title: title, Keep: keep})
}

// Fetch downloads again, or retries, the named parts (all of them if none are
// named). Nothing the user edited or removed is touched.
func (m *Manager) Fetch(user, item string, parts []string) (*store.Item, error) {
	if len(parts) == 0 {
		parts = everything
	}
	it, err := m.Store.Get(user, item)
	if err != nil {
		return nil, err
	}
	parts = slices.DeleteFunc(slices.Clone(parts), func(p string) bool { return !slices.Contains(everything, p) })
	if it.URL == "" {
		parts = slices.DeleteFunc(parts, func(p string) bool { return p != Tags })
	}
	if len(parts) == 0 {
		return nil, ErrNoAddress
	}
	it, err = m.Store.Update(user, item, func(it *store.Item) error {
		queued(it, parts)
		return nil
	})
	if err != nil {
		return nil, err
	}
	payload := Payload{Want: parts}
	if slices.Contains(parts, Text) {
		// the text job queues the others when it knows what the page holds
		return it, m.enqueue(user, item, Text, payload)
	}
	for _, p := range parts {
		if p == Video {
			payload.Media = directVideo(it.URL)
		}
		if err := m.enqueue(user, item, p, payload); err != nil {
			return nil, err
		}
	}
	return it, nil
}

// directVideo recognises an address that is a video file itself.
func directVideo(address string) []plugins.Media {
	u, err := store.ParseURL(address)
	if err != nil {
		return nil
	}
	for _, ext := range []string{".mp4", ".webm", ".mov"} {
		if strings.HasSuffix(strings.ToLower(u.Path), ext) {
			return []plugins.Media{{Type: "video", URL: address}}
		}
	}
	return nil
}

// cleanUp removes the browser's page once no job needs it.
func (m *Manager) cleanUp(j job) {
	if j.payload.Clip != "" {
		if pending, err := m.pending(j.item, j.id, Text); err == nil && !pending {
			os.Remove(j.payload.Clip)
		}
	}
}
