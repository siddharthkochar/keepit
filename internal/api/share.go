package api

import (
	"errors"
	"maps"
	"net/http"
	"slices"

	"keepit/internal/accounts"
	"keepit/internal/store"
)

// The owner's side of sharing. What the other person can do is in shared.go.

var errNoPerson = apiError{http.StatusNotFound, "not_found", "There is no such person."}

// maxItemEvents is how many changed cards are sent one by one; with more, open
// screens load their lists again.
const maxItemEvents = 40

type who struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func named(users []accounts.User) []who {
	out := make([]who, len(users))
	for i, u := range users {
		out[i] = who{u.ID, u.Name}
	}
	return out
}

func (s *server) shareRoutes() {
	s.route("GET", "/people", s.signed(func(w http.ResponseWriter, _ *http.Request, user accounts.User) error {
		return reply(w, http.StatusOK, named(s.Accounts.Others(user.ID)))
	}))
	s.route("GET", "/shares", s.signed(s.shares))
	s.route("GET", "/shares/waiting", s.signed(s.waiting))
	s.route("GET", "/items/{id}/shares", s.guarded("id", s.itemShares))
	s.route("PUT", "/items/{id}/shares/{person}", s.guarded("id", s.shareItem(true)))
	s.route("DELETE", "/items/{id}/shares/{person}", s.guarded("id", s.shareItem(false)))
	s.route("POST", "/items/{id}/share-answer", s.guarded("id", s.shareAnswer))
	s.route("GET", "/tag-shares/{name...}", s.signed(s.tagShares))
	s.route("POST", "/tag-shares/{name...}", s.signed(s.shareWaiting))
	s.route("PUT", "/tag-shares/{person}/{name...}", s.signed(s.shareTag(true)))
	s.route("DELETE", "/tag-shares/{person}/{name...}", s.signed(s.shareTag(false)))
}

// sharesChanged tells the people, those just removed too, to load again.
func (s *server) sharesChanged(owner string, before []string) {
	people := append(s.Accounts.SharePeople(owner), before...)
	slices.Sort(people)
	for _, person := range slices.Compact(people) {
		s.Events.Publish(person, "shared", struct{}{})
	}
}

// personIn is the account named in the path. Sharing needs it to be turned on,
// stopping does not.
func (s *server) personIn(r *http.Request, owner string, on bool) (string, error) {
	u, err := s.Accounts.User(r.PathValue("person"))
	if errors.Is(err, accounts.ErrNotFound) || (err == nil && (u.ID == owner || on && u.Disabled)) {
		return "", errNoPerson
	}
	return u.ID, err
}

type itemShare struct {
	Item   store.View `json:"item"`
	People []who      `json:"people"`
}

type tagShare struct {
	Name    string `json:"name"`
	People  []who  `json:"people"`
	Shared  int    `json:"shared"`
	Waiting int    `json:"waiting"`
}

func (s *server) shares(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	open := s.unlocked(r, user.ID)
	byTag := s.Accounts.SharedTargets(user.ID, accounts.ShareTag)
	tags := []tagShare{}
	for _, name := range slices.Sorted(maps.Keys(byTag)) {
		if !open && slices.Contains(s.Accounts.PrivateTags(user.ID), name) {
			continue
		}
		shared, waiting, err := s.Store.TagPosts(user.ID, name)
		if err != nil {
			return err
		}
		unanswered := len(slices.DeleteFunc(waiting, func(p store.Post) bool { return p.No }))
		tags = append(tags, tagShare{name, named(byTag[name]), len(shared), unanswered})
	}
	direct := s.Accounts.SharedTargets(user.ID, accounts.ShareItem)
	ids := slices.Sorted(maps.Keys(direct))
	slices.Reverse(ids) // ids start with the time
	views, _, err := s.Store.Pick(user.ID, store.Filter{Show: s.trashShow(r, user.ID)}, ids, 0, len(ids))
	if err != nil {
		return err
	}
	items := []itemShare{}
	for i := range views {
		s.Jobs.Decorate(user.ID, &views[i])
		items = append(items, itemShare{views[i], named(direct[views[i].ID])})
	}
	return reply(w, http.StatusOK, map[string]any{"tags": tags, "items": items})
}

func (s *server) waiting(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	offset, limit := window(r)
	tags := slices.Sorted(maps.Keys(s.Accounts.SharedTargets(user.ID, accounts.ShareTag)))
	views, total, err := s.Store.Waiting(user.ID, tags, offset, limit)
	if err != nil {
		return err
	}
	for i := range views {
		s.Jobs.Decorate(user.ID, &views[i])
	}
	return reply(w, http.StatusOK, page{Items: views, Next: nextPage(offset, len(views), total), Total: total})
}

// The calls below look the item up first, so that someone else's id is a 404
// whatever the rest of the request says.

func (s *server) itemShares(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	it, err := s.Store.Get(user.ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	people := s.Accounts.SharedTargets(user.ID, accounts.ShareItem)[it.ID]
	return reply(w, http.StatusOK, map[string]any{"people": named(people)})
}

func (s *server) shareItem(on bool) handler {
	return func(w http.ResponseWriter, r *http.Request, user accounts.User) error {
		it, err := s.Store.Get(user.ID, r.PathValue("id"))
		if err != nil {
			return err
		}
		person, err := s.personIn(r, user.ID, on)
		if err != nil {
			return err
		}
		if on && s.Store.IsHidden(user.ID, it.State.Private, it.Tags) {
			return store.ErrHidden
		}
		before := s.Accounts.SharePeople(user.ID)
		if err := s.Accounts.SetShare(accounts.Share{Owner: user.ID, Person: person, Kind: accounts.ShareItem, Target: it.ID}, on); err != nil {
			return err
		}
		s.sharesChanged(user.ID, before)
		view := s.Jobs.View(it)
		s.Events.Publish(user.ID, "item", view)
		return reply(w, http.StatusOK, view)
	}
}

func (s *server) shareAnswer(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	it, err := s.Store.Get(user.ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	var body struct {
		Tag   string
		Share bool
	}
	if err := read(w, r, &body, maxBody); err != nil {
		return err
	}
	tag := store.NormalTag(body.Tag)
	if tag == "" {
		return store.ErrBadTag
	}
	if it, err = s.Store.Answer(user.ID, it.ID, tag, body.Share); err != nil {
		return err
	}
	s.sharesChanged(user.ID, nil)
	return reply(w, http.StatusOK, s.Jobs.View(it))
}

func tagIn(r *http.Request) (string, error) {
	tag := store.NormalTag(r.PathValue("name"))
	if tag == "" {
		return "", store.ErrBadTag
	}
	return tag, nil
}

func (s *server) tagShares(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	tag, err := tagIn(r)
	if err != nil {
		return err
	}
	shared, waiting, err := s.Store.TagPosts(user.ID, tag)
	if err != nil {
		return err
	}
	people := s.Accounts.SharedTargets(user.ID, accounts.ShareTag)[tag]
	return reply(w, http.StatusOK, map[string]any{"people": named(people), "shared": shared, "waiting": waiting})
}

// shareWaiting says Yes for exactly the posts that were shown to the owner.
func (s *server) shareWaiting(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	tag, err := tagIn(r)
	if err != nil {
		return err
	}
	var body struct{ IDs []string }
	if err := read(w, r, &body, maxBody); err != nil {
		return err
	}
	defer s.sharesChanged(user.ID, nil)
	for _, id := range body.IDs {
		_, err := s.Store.Answer(user.ID, id, tag, true)
		if err != nil && !errors.Is(err, store.ErrNotFound) && !errors.Is(err, store.ErrHidden) {
			return err
		}
	}
	return s.tagShares(w, r, user)
}

func (s *server) shareTag(on bool) handler {
	return func(w http.ResponseWriter, r *http.Request, user accounts.User) error {
		tag, err := tagIn(r)
		if err != nil {
			return err
		}
		person, err := s.personIn(r, user.ID, on)
		if err != nil {
			return err
		}
		if on && slices.Contains(s.Accounts.PrivateTags(user.ID), tag) {
			return store.ErrHidden
		}
		before := s.Accounts.SharePeople(user.ID)
		if err := s.Accounts.SetShare(accounts.Share{Owner: user.ID, Person: person, Kind: accounts.ShareTag, Target: tag}, on); err != nil {
			return err
		}
		s.sharesChanged(user.ID, before)
		if err := s.cardsChanged(user.ID, tag); err != nil {
			return err
		}
		people := s.Accounts.SharedTargets(user.ID, accounts.ShareTag)[tag]
		return reply(w, http.StatusOK, map[string]any{"people": named(people)})
	}
}

// cardsChanged updates the owner's open screens after a tag's shares changed.
func (s *server) cardsChanged(user, tag string) error {
	s.tagsChanged(user)
	views, total, err := s.Store.List(user, store.Filter{Tag: tag}, 0, maxItemEvents)
	if err != nil {
		return err
	}
	if total > maxItemEvents {
		s.privateChanged(user)
		return nil
	}
	for i := range views {
		s.Jobs.Decorate(user, &views[i])
		s.Events.Publish(user, "item", views[i])
	}
	return nil
}
