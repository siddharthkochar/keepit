package api

import (
	"net/http"
	"slices"
	"time"

	"keepit/internal/accounts"
	"keepit/internal/store"
)

// What another person shares with the one asking. These are the only calls that
// reach someone else's item, and none of them changes anything.

// sharedItem names every field the other person gets. A new field of an item
// stays with its owner until it is added here.
type sharedItem struct {
	ID      string            `json:"id"`
	Kind    string            `json:"kind"`
	URL     string            `json:"url"`
	Site    string            `json:"site"`
	Title   string            `json:"title"`
	Text    string            `json:"text"`
	Created time.Time         `json:"created"`
	Updated time.Time         `json:"updated"`
	Tags    []string          `json:"tags"`
	Media   []store.MediaView `json:"media"`
	Owner   who               `json:"owner"`
}

func (s *server) sharedRoutes() {
	s.route("GET", "/shared", s.signed(s.sharedList))
	s.route("GET", "/shared/items/{id}", s.signed(s.sharedOne))
}

func (s *server) sharedView(person, owner string, v store.View) (sharedItem, error) {
	u, err := s.Accounts.User(owner)
	if err != nil {
		return sharedItem{}, err
	}
	tags, err := s.Store.SharedTags(person, owner, v.ID)
	out := sharedItem{ID: v.ID, Kind: v.Kind, URL: v.URL, Site: v.Site, Title: v.Title, Text: v.Text, Created: v.Created, Updated: v.Updated,
		Tags: tags, Media: []store.MediaView{}, Owner: who{u.ID, u.Name}}
	for _, m := range v.Media {
		file := v.ID + "/" + m.ID
		shared := store.MediaView{ID: m.ID, Type: m.Type, Name: m.Name, Mime: m.Mime, Size: m.Size, Width: m.Width, Height: m.Height,
			Duration: m.Duration, URL: "/shared/media/" + file}
		if m.Thumb != "" {
			shared.Thumb = "/shared/thumb/" + file
		}
		out.Media = append(out.Media, shared)
	}
	return out, err
}

func (s *server) sharedList(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	offset, limit := window(r)
	found, total, err := s.Store.SharedList(user.ID, r.URL.Query().Get("from"), offset, limit)
	if err != nil {
		return err
	}
	items := []sharedItem{}
	for _, o := range found {
		item, err := s.sharedView(user.ID, o.Owner, o.View)
		if err != nil {
			return err
		}
		items = append(items, item)
	}
	owners, err := s.Store.SharedOwners(user.ID)
	if err != nil {
		return err
	}
	people := slices.DeleteFunc(s.Accounts.Others(user.ID), func(u accounts.User) bool { return !slices.Contains(owners, u.ID) })
	return reply(w, http.StatusOK, map[string]any{"items": items, "next": nextPage(offset, len(found), total), "total": total,
		"people": named(people)})
}

func (s *server) sharedOne(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	it, err := s.Store.Shared(user.ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	item, err := s.sharedView(user.ID, it.User, it.View())
	if err != nil {
		return err
	}
	return reply(w, http.StatusOK, item)
}

func (s *server) sharedFile(r *http.Request, person string) (*store.Item, store.Media, error) {
	it, err := s.Store.Shared(person, r.PathValue("item"))
	if err != nil {
		return nil, store.Media{}, err
	}
	m, ok := it.FindMedia(r.PathValue("mid"))
	if !ok {
		return nil, m, errNoMedia
	}
	return it, m, nil
}

// The browser asks again each time, so that stopping a share works at once.
const sharedCache = "private, no-cache"

func (s *server) sharedMedia(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	it, m, err := s.sharedFile(r, user.ID)
	if err != nil {
		return err
	}
	return sendMedia(w, r, it, m, sharedCache)
}

func (s *server) sharedThumb(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	it, m, err := s.sharedFile(r, user.ID)
	if err != nil {
		return err
	}
	return sendThumb(w, r, it, m, sharedCache)
}
