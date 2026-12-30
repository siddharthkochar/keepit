package api

import (
	"encoding/json"
	"net/http"

	"keepit/internal/accounts"
	"keepit/internal/events"
	"keepit/internal/store"
)

// Hidden items are only given to a login session that has entered the PIN. An API
// token never has.

var errLocked = apiError{http.StatusForbidden, "locked", "This is private. Open your private items with your PIN first."}

func session(r *http.Request) string {
	if r.Header.Get("Authorization") != "" {
		return ""
	}
	c, err := r.Cookie(cookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

func (s *server) unlocked(r *http.Request, user string) bool {
	return s.Accounts.Unlocked(user, session(r))
}

// allowed refuses a hidden item while the private screen is locked.
func (s *server) allowed(r *http.Request, user, item string) error {
	if s.unlocked(r, user) {
		return nil
	}
	hidden, err := s.Store.Hidden(user, item)
	if err == nil && hidden {
		err = errLocked
	}
	return err
}

// guarded wraps every handler whose path names an item.
func (s *server) guarded(param string, h handler) http.HandlerFunc {
	return s.signed(func(w http.ResponseWriter, r *http.Request, user accounts.User) error {
		if err := s.allowed(r, user.ID, r.PathValue(param)); err != nil {
			return err
		}
		return h(w, r, user)
	})
}

// shown is the item as this request may see it: of a hidden one only that it exists.
func (s *server) shown(it *store.Item, open bool) store.View {
	view := s.Jobs.View(it)
	if !view.Hidden || open {
		return view
	}
	return store.View{ID: view.ID, Version: view.Version, Kind: view.Kind, Created: view.Created, Updated: view.Updated, Complete: true,
		Tags: []string{}, Media: []store.MediaView{}, Jobs: []store.JobView{}, Hidden: true}
}

// forStream turns a change of a hidden item into its removal for a locked session.
func (s *server) forStream(r *http.Request, user string, event events.Event) events.Event {
	if event.Name != "item" || s.unlocked(r, user) {
		return event
	}
	var item struct {
		ID     string `json:"id"`
		Hidden bool   `json:"hidden"`
	}
	if err := json.Unmarshal(event.Data, &item); err == nil && !item.Hidden {
		return event
	}
	data, _ := json.Marshal(map[string]string{"id": item.ID})
	return events.Event{Name: "removed", Data: data}
}

func (s *server) privateRoutes() {
	s.route("GET", "/private", s.signed(func(w http.ResponseWriter, r *http.Request, user accounts.User) error {
		return s.privateState(w, r, user)
	}))
	s.route("POST", "/private/pin", s.signed(s.setPin))
	s.route("POST", "/private/unlock", s.signed(s.unlock))
	s.route("POST", "/private/lock", s.signed(func(w http.ResponseWriter, r *http.Request, user accounts.User) error {
		s.Accounts.Lock(session(r))
		s.privateChanged(user.ID)
		return s.privateState(w, r, user)
	}))
	s.route("POST", "/private/keep", s.signed(func(w http.ResponseWriter, r *http.Request, user accounts.User) error {
		s.Accounts.KeepUnlocked(user.ID, session(r))
		return s.privateState(w, r, user)
	}))
	s.route("PUT", "/private/tags/{name...}", s.signed(func(w http.ResponseWriter, r *http.Request, user accounts.User) error {
		return s.markTag(w, r, user, true)
	}))
	s.route("DELETE", "/private/tags/{name...}", s.signed(func(w http.ResponseWriter, r *http.Request, user accounts.User) error {
		return s.markTag(w, r, user, false)
	}))
	s.route("PUT", "/items/{id}/private", s.guarded("id", func(w http.ResponseWriter, r *http.Request, user accounts.User) error {
		return s.markItem(w, r, user, true)
	}))
	s.route("DELETE", "/items/{id}/private", s.guarded("id", func(w http.ResponseWriter, r *http.Request, user accounts.User) error {
		return s.markItem(w, r, user, false)
	}))
}

// privateChanged makes every open screen of the user load its lists again.
func (s *server) privateChanged(user string) { s.Events.Publish(user, "private", struct{}{}) }

func (s *server) privateState(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	open := s.unlocked(r, user.ID)
	tags := []string{}
	if open {
		tags = append(tags, s.Accounts.PrivateTags(user.ID)...)
	}
	return reply(w, http.StatusOK, map[string]any{"pinSet": s.Accounts.HasPin(user.ID), "unlocked": open, "tags": tags})
}

func (s *server) setPin(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	var body struct{ Pin, Password string }
	if err := read(w, r, &body, maxBody); err != nil {
		return err
	}
	if session(r) == "" {
		return errForbidden
	}
	if err := s.Accounts.SetPin(user, body.Pin, body.Password); err != nil {
		return notSignedOut(err)
	}
	s.privateChanged(user.ID)
	return s.privateState(w, r, user)
}

func (s *server) unlock(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	var body struct{ Pin string }
	if err := read(w, r, &body, maxBody); err != nil {
		return err
	}
	if session(r) == "" {
		return errLocked
	}
	if err := s.Accounts.Unlock(user.ID, session(r), body.Pin); err != nil {
		return err
	}
	s.privateChanged(user.ID)
	return s.privateState(w, r, user)
}

func (s *server) markTag(w http.ResponseWriter, r *http.Request, user accounts.User, on bool) error {
	tag := store.NormalTag(r.PathValue("name"))
	if tag == "" {
		return store.ErrBadTag
	}
	if !on && !s.unlocked(r, user.ID) {
		return errLocked
	}
	if on && !s.Accounts.HasPin(user.ID) {
		return accounts.ErrNoPin
	}
	people := s.Accounts.SharePeople(user.ID)
	if err := s.Accounts.SetPrivateTag(user.ID, tag, on); err != nil {
		return err
	}
	s.privateChanged(user.ID)
	s.sharesChanged(user.ID, people)
	return s.privateState(w, r, user)
}

func (s *server) markItem(w http.ResponseWriter, r *http.Request, user accounts.User, on bool) error {
	if on && !s.Accounts.HasPin(user.ID) {
		return accounts.ErrNoPin
	}
	it, err := s.Store.SetPrivate(user.ID, r.PathValue("id"), on)
	if err != nil {
		return err
	}
	s.tagsChanged(user.ID)
	return reply(w, http.StatusOK, s.shown(it, s.unlocked(r, user.ID)))
}
