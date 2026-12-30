package api

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"keepit/internal/accounts"
	"keepit/internal/store"
)

const (
	defaultPage = 60
	maxPage     = 200
)

func (s *server) now() time.Time { return time.Now().UTC().Truncate(time.Second) }

func (s *server) itemRoutes() {
	s.route("GET", "/items", s.signed(s.list))
	s.route("POST", "/items", s.signed(s.create))
	s.route("GET", "/items/{id}", s.guarded("id", s.withItem(func(r *http.Request, user string) (*store.Item, error) {
		return s.Store.Get(user, r.PathValue("id"))
	})))
	s.route("PATCH", "/items/{id}", s.guarded("id", s.patch))
	s.route("DELETE", "/items/{id}", s.guarded("id", s.remove))
	s.route("POST", "/items/{id}/restore", s.guarded("id", s.withItem(func(r *http.Request, user string) (*store.Item, error) {
		defer s.tagsChanged(user)
		return s.Store.Restore(user, r.PathValue("id"))
	})))
	s.route("POST", "/items/{id}/fetch", s.guarded("id", s.fetch))
	s.route("DELETE", "/items/{id}/media/{mid}", s.guarded("id", s.withItem(func(r *http.Request, user string) (*store.Item, error) {
		return s.changeMedia(r, user, func(it *store.Item, id string) bool { return it.RemoveMedia(id, s.now()) })
	})))
	s.route("POST", "/items/{id}/media/{mid}/restore", s.guarded("id", s.withItem(func(r *http.Request, user string) (*store.Item, error) {
		return s.changeMedia(r, user, (*store.Item).RestoreMedia)
	})))
	s.route("DELETE", "/trash", s.signed(func(w http.ResponseWriter, r *http.Request, user accounts.User) error {
		if err := s.Store.EmptyTrash(user.ID, s.trashShow(r, user.ID)); err != nil {
			return err
		}
		return reply(w, http.StatusOK, nil)
	}))
	s.route("POST", "/share", s.share)
	s.mux.HandleFunc("POST /share", s.share)

	s.route("GET", "/tags", s.signed(func(w http.ResponseWriter, r *http.Request, user accounts.User) error {
		show, err := s.show(r, user.ID)
		if err != nil {
			return err
		}
		tags, err := s.Store.Tags(user.ID, show)
		if err != nil {
			return err
		}
		return reply(w, http.StatusOK, tags)
	}))
	// {name...} so that any tag name can be addressed
	s.route("PATCH", "/tags/{name...}", s.signed(s.renameTag))
	s.route("DELETE", "/tags/{name...}", s.signed(func(w http.ResponseWriter, r *http.Request, user accounts.User) error {
		return s.changeTag(w, r, user, "")
	}))
}

// show reads which items a list is asked for: the open ones, or with private=1 the hidden ones.
func (s *server) show(r *http.Request, user string) (store.Show, error) {
	if r.URL.Query().Get("private") != "1" {
		return store.NotHidden, nil
	}
	if !s.unlocked(r, user) {
		return store.NotHidden, errLocked
	}
	return store.OnlyHidden, nil
}

// trashShow: hidden items in Trash are only seen, and only deleted, while unlocked.
func (s *server) trashShow(r *http.Request, user string) store.Show {
	if s.unlocked(r, user) {
		return store.Everything
	}
	return store.NotHidden
}

func (s *server) tagsChanged(user string) { s.Events.Publish(user, "tags", struct{}{}) }

// withItem answers with one item.
func (s *server) withItem(do func(r *http.Request, user string) (*store.Item, error)) handler {
	return func(w http.ResponseWriter, r *http.Request, user accounts.User) error {
		it, err := do(r, user.ID)
		if err != nil {
			return err
		}
		return reply(w, http.StatusOK, s.Jobs.View(it))
	}
}

var errNoMedia = apiError{http.StatusNotFound, "not_found", "That file is not there any more."}

func (s *server) changeMedia(r *http.Request, user string, change func(*store.Item, string) bool) (*store.Item, error) {
	return s.Store.Update(user, r.PathValue("id"), func(it *store.Item) error {
		if !change(it, r.PathValue("mid")) {
			return errNoMedia
		}
		return nil
	})
}

type page struct {
	Items []store.View `json:"items"`
	Next  *string      `json:"next"`
	Total int          `json:"total"`
}

func (s *server) list(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	query := r.URL.Query()
	filter := store.Filter{Kind: query.Get("kind"), Tag: query.Get("tag"), Trash: query.Get("trash") == "1"}
	var err error
	if filter.Show, err = s.show(r, user.ID); err != nil {
		return err
	}
	if filter.Trash {
		filter.Show = s.trashShow(r, user.ID)
	}
	offset, limit := window(r)
	var result page
	if q := strings.TrimSpace(query.Get("q")); q != "" {
		result.Items, result.Total, err = s.searchPage(r.Context(), user.ID, q, filter, offset, limit)
	} else {
		result.Items, result.Total, err = s.Store.List(user.ID, filter, offset, limit)
	}
	if errors.Is(err, context.Canceled) {
		return nil // the user typed on; nobody waits for this answer
	}
	if err != nil {
		return err
	}
	for i := range result.Items {
		s.Jobs.Decorate(user.ID, &result.Items[i])
	}
	result.Next = nextPage(offset, len(result.Items), result.Total)
	return reply(w, http.StatusOK, result)
}

// window is the page a list request asks for.
func window(r *http.Request) (offset, limit int) {
	limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || limit <= 0 {
		limit = defaultPage
	}
	offset, err = strconv.Atoi(r.URL.Query().Get("cursor"))
	if err != nil || offset < 0 {
		offset = 0
	}
	return offset, min(limit, maxPage)
}

// nextPage is the cursor after this page, or nil at the end.
func nextPage(offset, count, total int) *string {
	end := offset + count
	if end >= total || count == 0 {
		return nil
	}
	next := strconv.Itoa(end)
	return &next
}

func (s *server) searchPage(ctx context.Context, user, q string, filter store.Filter, offset, limit int) ([]store.View, int, error) {
	hits, err := s.Search.Search(ctx, user, q)
	if err != nil {
		return nil, 0, err
	}
	ids := make([]string, len(hits))
	matches := make(map[string]store.Match, len(hits))
	for i, hit := range hits {
		ids[i] = hit.ID
		matches[hit.ID] = store.Match{Field: hit.Field, Line: hit.Line}
	}
	views, total, err := s.Store.Pick(user, filter, ids, offset, limit)
	for i := range views {
		match := matches[views[i].ID]
		views[i].Match = &match
	}
	return views, total, err
}

func (s *server) create(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	var body struct {
		URL   string   `json:"url"`
		Title string   `json:"title"`
		Text  string   `json:"text"`
		Tags  []string `json:"tags"`
	}
	if err := read(w, r, &body, maxBody); err != nil {
		return err
	}
	var it *store.Item
	var existing bool
	var err error
	if body.URL != "" {
		it, existing, err = s.Jobs.SaveURL(user.ID, body.URL)
	} else {
		it, err = s.Jobs.SaveNote(user.ID, body.Title, body.Text, body.Tags)
		if err == nil {
			it, err = s.Store.Get(user.ID, it.ID)
		}
		s.tagsChanged(user.ID)
	}
	if err != nil {
		return err
	}
	return s.saved(w, it, existing, s.unlocked(r, user.ID))
}

func (s *server) saved(w http.ResponseWriter, it *store.Item, existing, open bool) error {
	view := s.shown(it, open)
	view.Existing = existing
	if existing {
		return reply(w, http.StatusOK, view)
	}
	return reply(w, http.StatusCreated, view)
}

func (s *server) patch(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	var body struct {
		Version    int       `json:"version"`
		Title      *string   `json:"title"`
		Text       *string   `json:"text"`
		Tags       *[]string `json:"tags"`
		MediaOrder []string  `json:"mediaOrder"`
	}
	if err := read(w, r, &body, 8<<20); err != nil {
		return err
	}
	it, err := s.Store.Update(user.ID, r.PathValue("id"), func(it *store.Item) error {
		if it.State.Version != body.Version {
			return store.ErrStale
		}
		if body.Title != nil {
			it.EditTitle(*body.Title)
		}
		if body.Text != nil {
			it.EditText(*body.Text)
		}
		if body.Tags != nil {
			it.EditTags(*body.Tags)
		}
		if body.MediaOrder != nil {
			it.Reorder(body.MediaOrder)
		}
		return nil
	})
	if errors.Is(err, store.ErrStale) {
		fail(w, err, map[string]any{"current": s.Jobs.View(it)})
		return nil
	}
	if err != nil {
		return err
	}
	if body.Tags != nil {
		s.tagsChanged(user.ID)
	}
	return reply(w, http.StatusOK, s.Jobs.View(it))
}

func (s *server) remove(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	id := r.PathValue("id")
	if r.URL.Query().Get("forever") == "1" {
		if err := s.Store.DeleteForever(user.ID, id); err != nil {
			return err
		}
		return reply(w, http.StatusOK, nil)
	}
	it, err := s.Store.Trash(user.ID, id)
	if err != nil {
		return err
	}
	s.tagsChanged(user.ID)
	return reply(w, http.StatusOK, s.Jobs.View(it))
}

func (s *server) fetch(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	var body struct {
		Parts []string `json:"parts"`
	}
	if r.ContentLength != 0 {
		if err := read(w, r, &body, maxBody); err != nil {
			return err
		}
	}
	it, err := s.Jobs.Fetch(user.ID, r.PathValue("id"), body.Parts)
	if err != nil {
		return err
	}
	return reply(w, http.StatusOK, s.Jobs.View(it))
}

func (s *server) renameTag(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	var body struct{ Name string }
	if err := read(w, r, &body, maxBody); err != nil {
		return err
	}
	if store.NormalTag(body.Name) == "" {
		return store.ErrBadTag
	}
	return s.changeTag(w, r, user, body.Name)
}

// changeTag renames a tag, or deletes it if the new name is empty. Its items
// never stop being hidden by this: the mark moves to the new name, or to the items.
func (s *server) changeTag(w http.ResponseWriter, r *http.Request, user accounts.User, name string) error {
	old, target := store.NormalTag(r.PathValue("name")), store.NormalTag(name)
	private := old != target && slices.Contains(s.Accounts.PrivateTags(user.ID), old)
	if private && !s.unlocked(r, user.ID) {
		return errLocked
	}
	// decided before anything is written: afterwards the new name has items
	free := false
	if target != "" && old != target {
		used, err := s.Store.HasTag(user.ID, target)
		if err != nil {
			return err
		}
		free = !used && !s.Accounts.TagShared(user.ID, target) && !slices.Contains(s.Accounts.PrivateTags(user.ID), target)
	}
	shared := old != "" && old != target && s.Accounts.TagShared(user.ID, old)
	defer s.sharesChanged(user.ID, s.Accounts.SharePeople(user.ID))
	if private {
		var err error
		if target != "" {
			err = s.Accounts.SetPrivateTag(user.ID, target, true)
		} else {
			err = s.Store.SetPrivateByTag(user.ID, old)
		}
		if err != nil {
			return err
		}
		defer s.privateChanged(user.ID)
	}
	defer s.tagsChanged(user.ID)
	// shares first: a failure half way then leaves less shared, never more
	if shared {
		var err error
		if free && !private {
			err = s.Accounts.MoveTagShares(user.ID, old, target)
		} else {
			err = s.Accounts.EndShares(user.ID, accounts.ShareTag, old)
		}
		if err != nil {
			return err
		}
	}
	// a private or shared tag may have no items
	if err := s.Store.RenameTag(user.ID, old, name, free); err != nil && !((private || shared) && errors.Is(err, store.ErrNotFound)) {
		return err
	}
	if private {
		if err := s.Accounts.SetPrivateTag(user.ID, old, false); err != nil {
			return err
		}
	}
	return reply(w, http.StatusOK, nil)
}

var sharedAddress = regexp.MustCompile(`https?://[^\s"<>]+`)

// share receives the phone's share menu, which posts a plain form and cannot add
// headers. Browsers say where a request came from; only our own app is accepted.
func (s *server) share(w http.ResponseWriter, r *http.Request) {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "none" && site != "same-origin" {
		fail(w, errHeader, nil)
		return
	}
	user, _, err := s.user(r)
	if errors.Is(err, errSignIn) {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	if err != nil {
		fail(w, err, nil)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	if err := r.ParseMultipartForm(maxBody); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		fail(w, errBadInput, nil)
		return
	}
	title, text := r.PostFormValue("title"), r.PostFormValue("text")
	// Android often puts the address into the text
	address := strings.TrimSpace(r.PostFormValue("url"))
	if address == "" {
		address = sharedAddress.FindString(text + " " + title)
	}
	var it *store.Item
	if address != "" {
		it, _, err = s.Jobs.SaveURL(user.ID, address)
	} else {
		it, err = s.Jobs.SaveNote(user.ID, title, text, nil)
	}
	if err != nil {
		fail(w, err, nil)
		return
	}
	http.Redirect(w, r, "/#/item/"+it.ID, http.StatusSeeOther)
}
