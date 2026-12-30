package app

import (
	"bufio"
	"database/sql"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"keepit/internal/store"
)

type listing struct {
	Items []store.View
	Total int
}

func (c *client) ids(path string) []string {
	c.t.Helper()
	var l listing
	if status := c.call("GET", path, nil, &l); status != 200 {
		c.t.Fatal(path, status)
	}
	out := []string{}
	for _, v := range l.Items {
		out = append(out, v.ID)
	}
	if len(out) != l.Total {
		c.t.Error(path, "total", l.Total, "but", len(out))
	}
	slices.Sort(out)
	return out
}

func (c *client) tagNames(path string) []string {
	c.t.Helper()
	var tags []store.TagCount
	if status := c.call("GET", path, nil, &tags); status != 200 {
		c.t.Fatal(path, status)
	}
	out := []string{}
	for _, tag := range tags {
		out = append(out, tag.Name)
	}
	return out
}

func (c *client) want(status int, method, path string, body any) {
	c.t.Helper()
	if got := c.call(method, path, body, nil); got != status {
		c.t.Errorf("%s %s: %d, want %d", method, path, got, status)
	}
}

func sorted(ids ...string) []string { slices.Sort(ids); return ids }

func TestPrivateItems(t *testing.T) {
	w := newWorld(t)
	a, server := w.open()
	defer func() { a.Disconnect(); server.Close(); a.Close() }()
	c := newClient(t, server.URL)
	c.setup()

	var marked, tagged, plain store.View
	address := w.address + "/post"
	c.call("POST", "/items", map[string]string{"url": address}, &marked)
	c.call("POST", "/items", map[string]any{"title": "Diary secretword", "tags": []string{"diary"}}, &tagged)
	c.call("POST", "/items", map[string]any{"title": "Plain", "tags": []string{"home"}}, &plain)
	marked = c.settled(marked.ID)
	c.settled(tagged.ID)
	c.settled(plain.ID)

	c.want(409, "PUT", "/items/"+marked.ID+"/private", nil) // no PIN yet
	c.want(409, "PUT", "/private/tags/diary", nil)
	c.want(400, "POST", "/private/pin", map[string]string{"pin": "12a4"})
	c.want(200, "POST", "/private/pin", map[string]string{"pin": "2468"})
	c.want(200, "PUT", "/items/"+marked.ID+"/private", nil)
	c.want(200, "PUT", "/private/tags/diary", nil)

	var token struct{ Token string }
	c.call("POST", "/me/tokens", map[string]string{"name": "app"}, &token)
	other := newClient(t, server.URL) // a second login of the same person
	other.call("POST", "/login", person, nil)

	media, thumb := marked.Media[0].URL, marked.Media[0].Thumb
	checkLocked := func(c *client) {
		t.Helper()
		for _, path := range []string{"/items", "/items?tag=diary", "/items?q=secretword", "/items?q=Fetched", "/items?trash=1"} {
			for _, id := range c.ids(path) {
				if id != plain.ID {
					t.Error("shown while locked:", path, id)
				}
			}
		}
		if tags := c.tagNames("/tags"); slices.Contains(tags, "diary") || slices.Contains(tags, "site.example") || !slices.Contains(tags, "home") {
			t.Error("tags while locked:", tags)
		}
		for _, id := range []string{marked.ID, tagged.ID} {
			path := "/items/" + id
			for _, call := range [][2]string{{"GET", path}, {"PATCH", path}, {"DELETE", path}, {"DELETE", path + "?forever=1"}, {"POST", path + "/restore"},
				{"POST", path + "/fetch"}, {"DELETE", path + "/media/m1"}, {"POST", path + "/media/m1/restore"},
				{"PUT", path + "/private"}, {"DELETE", path + "/private"}} {
				c.want(403, call[0], call[1], map[string]any{})
			}
			c.want(403, "POST", "/uploads", map[string]any{"itemId": id, "name": "a", "size": 3})
		}
		for _, call := range [][2]string{{"GET", media}, {"GET", thumb}, {"GET", "/items?private=1"}, {"GET", "/tags?private=1"},
			{"DELETE", "/private/tags/diary"}, {"DELETE", "/tags/diary"}} {
			c.want(403, call[0], call[1], nil)
		}
		c.want(403, "PATCH", "/tags/diary", map[string]string{"name": "public"})
		var again store.View
		if status := c.call("POST", "/items", map[string]string{"url": address}, &again); status != 200 || !again.Existing || !again.Hidden ||
			again.Title+again.Text+again.URL != "" || len(again.Media)+len(again.Tags) != 0 {
			t.Errorf("the same address again: %d %+v", status, again)
		}
	}
	checkLocked(c)
	if status, _, _ := c.get(media, ""); status != 403 {
		t.Error("file outside the API path:", status)
	}

	// live updates
	stream := func(c *client) *bufio.Scanner {
		response, err := c.http.Get(server.URL + "/api/v1/events")
		check(t, err)
		t.Cleanup(func() { response.Body.Close() })
		return bufio.NewScanner(response.Body)
	}
	next := func(lines *bufio.Scanner, name string) string {
		for lines.Scan() {
			if lines.Text() == "event: "+name {
				lines.Scan()
				return lines.Text()
			}
		}
		t.Fatal("no event", name)
		return ""
	}

	c.want(400, "POST", "/private/unlock", map[string]string{"pin": "0000"})
	c.want(200, "POST", "/private/unlock", map[string]string{"pin": "2468"})
	checkLocked(other) // the PIN opens only the session it was typed in
	if status, _, _ := other.get("/api/v1/items/"+marked.ID, token.Token); status != 403 {
		t.Error("an API token:", status)
	}
	// even together with an unlocked cookie
	if status, _, _ := c.get("/api/v1/items/"+marked.ID, token.Token); status != 403 {
		t.Error("an API token with the cookie:", status)
	}

	hidden := sorted(marked.ID, tagged.ID)
	if got := c.ids("/items?private=1"); !slices.Equal(got, hidden) {
		t.Error("private list:", got)
	}
	if got := c.ids("/items?private=1&q=secretword"); !slices.Equal(got, []string{tagged.ID}) {
		t.Error("private search:", got)
	}
	if got := c.ids("/items"); !slices.Equal(got, []string{plain.ID}) {
		t.Error("the main list stays without them:", got)
	}
	if got := c.tagNames("/tags?private=1"); !slices.Contains(got, "diary") || slices.Contains(got, "home") {
		t.Error("private tags:", got)
	}
	if status, header, _ := c.get(thumb, ""); status != 200 || header.Get("Cache-Control") != "no-store" {
		t.Error("thumb:", status, header.Get("Cache-Control"))
	}

	mine, theirs := stream(c), stream(other)
	v := c.item(tagged.ID)
	c.want(200, "PATCH", "/items/"+tagged.ID, map[string]any{"version": v.Version, "text": "liveword"})
	if data := next(mine, "item"); !strings.Contains(data, "liveword") {
		t.Error("live, unlocked:", data)
	}
	if data := next(theirs, "removed"); !strings.Contains(data, tagged.ID) || strings.Contains(data, "liveword") {
		t.Error("live, locked:", data)
	}

	// Trash: emptying it while locked leaves what cannot be seen
	c.want(200, "DELETE", "/items/"+marked.ID, nil)
	other.want(200, "DELETE", "/trash", nil)
	if got := c.ids("/items?trash=1"); !slices.Equal(got, []string{marked.ID}) {
		t.Error("trash, unlocked:", got)
	}
	c.want(200, "POST", "/items/"+marked.ID+"/restore", nil)

	// changing a private tag never shows its items
	c.want(200, "PATCH", "/tags/diary", map[string]string{"name": "journal"})
	if got := c.ids("/items?private=1&tag=journal"); !slices.Equal(got, []string{tagged.ID}) {
		t.Error("after renaming:", got)
	}
	c.want(200, "DELETE", "/tags/journal", nil)
	if got := c.ids("/items?private=1"); !slices.Equal(got, hidden) {
		t.Error("after deleting the tag:", got)
	}
	c.want(200, "DELETE", "/items/"+tagged.ID+"/private", nil)
	if got := c.ids("/items"); !slices.Equal(got, sorted(plain.ID, tagged.ID)) {
		t.Error("after showing it again:", got)
	}

	// a new PIN needs the password and locks
	c.want(400, "POST", "/private/pin", map[string]string{"pin": "1357"})
	c.want(200, "POST", "/private/pin", map[string]string{"pin": "1357", "password": person["password"]})
	c.want(403, "GET", "/items/"+marked.ID, nil)
	c.want(200, "POST", "/private/unlock", map[string]string{"pin": "1357"})
	c.want(200, "GET", "/items/"+marked.ID, nil)
	c.want(200, "POST", "/private/lock", nil)
	c.want(403, "GET", "/items/"+marked.ID, nil)
	for range 5 {
		c.want(400, "POST", "/private/unlock", map[string]string{"pin": "0000"})
	}
	c.want(429, "POST", "/private/unlock", map[string]string{"pin": "1357"})
}

// An index made before private items existed is used as it is, and the marks
// come back when the index is built again.
func TestPrivateSurvivesTheIndex(t *testing.T) {
	w := newWorld(t)
	a, server := w.open()
	c := newClient(t, server.URL)
	c.setup()
	var note store.View
	c.call("POST", "/items", map[string]any{"title": "Note"}, &note)
	c.settled(note.ID)
	server.Close()
	a.Close()
	db, err := sql.Open("sqlite", filepath.Join(w.config, "index.db"))
	check(t, err)
	_, err = db.Exec("DROP TABLE item_private")
	check(t, err)
	check(t, db.Close())

	a, server = w.open()
	defer func() { a.Disconnect(); server.Close(); a.Close() }()
	c = newClient(t, server.URL)
	c.call("POST", "/login", person, nil)
	if got := c.ids("/items"); len(got) != 1 {
		t.Fatal("old index:", got)
	}
	c.want(200, "POST", "/private/pin", map[string]string{"pin": "2468"})
	c.want(200, "PUT", "/items/"+note.ID+"/private", nil)
	_, err = a.Store.Rescan("")
	check(t, err)
	if got := c.ids("/items"); len(got) != 0 {
		t.Error("shown after a rescan:", got)
	}
}

func (c *client) get(path, token string) (int, http.Header, error) {
	r, err := http.NewRequest("GET", c.base+path, nil)
	check(c.t, err)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	client := c.http
	client.Timeout = 5 * time.Second
	response, err := client.Do(r)
	check(c.t, err)
	response.Body.Close()
	return response.StatusCode, response.Header, nil
}
