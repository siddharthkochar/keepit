package app

import (
	"bufio"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"keepit/internal/accounts"
	"keepit/internal/store"
)

// party is one server with the administrator and two more people.
type party struct {
	t                          *testing.T
	w                          *world
	a                          *App
	server                     *httptest.Server
	owner, friend, third       *client
	ownerID, friendID, thirdID string
}

func newParty(t *testing.T) *party {
	p := &party{t: t, w: newWorld(t)}
	p.a, p.server = p.w.open()
	t.Cleanup(func() { p.a.Disconnect(); p.server.Close(); p.a.Close() })
	p.owner = newClient(t, p.server.URL)
	p.owner.setup()
	var me struct{ User struct{ ID string } }
	p.owner.call("GET", "/me", nil, &me)
	p.ownerID = me.User.ID
	p.friend, p.friendID = p.join("friend")
	p.third, p.thirdID = p.join("third")
	return p
}

func (p *party) join(name string) (*client, string) {
	var invite struct{ URL string }
	p.owner.call("POST", "/invites", nil, &invite)
	c := newClient(p.t, p.server.URL)
	var made struct{ ID string }
	code := invite.URL[strings.LastIndex(invite.URL, "/")+1:]
	if status := c.call("POST", "/invites/"+code, map[string]string{"name": name, "password": "another-password"}, &made); status != 200 {
		p.t.Fatal("join:", status)
	}
	return c, made.ID
}

func (p *party) note(c *client, title string, tags ...string) store.View {
	p.t.Helper()
	var v store.View
	if status := c.call("POST", "/items", map[string]any{"title": title, "tags": tags}, &v); status != 201 {
		p.t.Fatal("note:", status)
	}
	return c.settled(v.ID)
}

// automatic changes an item the way rules and the AI service do.
func (p *party) automatic(id string, change func(it *store.Item)) {
	p.t.Helper()
	_, err := p.a.Store.Update(p.ownerID, id, func(it *store.Item) error { change(it); return nil })
	check(p.t, err)
}

func (p *party) add(id string, tags ...string) {
	p.t.Helper()
	p.automatic(id, func(it *store.Item) { it.AddTags(tags) })
}

func (p *party) retag(id string, tags ...string) {
	p.t.Helper()
	p.owner.want(200, "PATCH", "/items/"+id, map[string]any{"version": p.owner.item(id).Version, "tags": tags})
}

func (p *party) shareTag(tag string) {
	p.t.Helper()
	p.owner.want(200, "PUT", "/tag-shares/"+p.friendID+"/"+tag, nil)
}

func (p *party) answer(id, tag string, yes bool) {
	p.t.Helper()
	p.owner.want(200, "POST", "/items/"+id+"/share-answer", map[string]any{"tag": tag, "share": yes})
}

func (p *party) sees(want ...string) {
	p.t.Helper()
	if got := p.friend.ids("/shared"); !slices.Equal(got, sorted(append([]string{}, want...)...)) {
		p.t.Errorf("the friend sees %v, want %v", got, want)
	}
}

func (c *client) raw(path string) (int, string) {
	c.t.Helper()
	response, err := c.http.Get(c.base + path)
	check(c.t, err)
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	check(c.t, err)
	return response.StatusCode, string(data)
}

type preview struct {
	Shared, Waiting []store.Post
}

func (p *party) preview(tag string) preview {
	p.t.Helper()
	var out preview
	if status := p.owner.call("GET", "/tag-shares/"+tag, nil, &out); status != 200 {
		p.t.Fatal("preview:", status)
	}
	return out
}

func asks(v store.View) []string {
	out := []string{}
	for _, a := range v.Ask {
		out = append(out, a.Tag+":"+strings.Join(a.People, ","))
	}
	return out
}

func TestShareOnlyTheOwnersTags(t *testing.T) {
	p := newParty(t)
	mine := p.note(p.owner, "Mine", "trip")
	auto := p.note(p.owner, "Auto")
	refused := p.note(p.owner, "Refused")
	p.add(auto.ID, "trip")
	p.add(refused.ID, "trip")
	p.shareTag("trip")
	p.sees(mine.ID)

	v := p.owner.item(auto.ID)
	if got := asks(v); !slices.Equal(got, []string{"trip:friend"}) || len(v.SharedWith) != 0 {
		t.Error("the automatic tag:", got, v.SharedWith)
	}
	if v := p.owner.item(mine.ID); !slices.Equal(v.SharedWith, []string{"friend"}) || len(v.Ask) != 0 {
		t.Error("the own tag:", v.SharedWith, v.Ask)
	}
	if got := p.owner.ids("/shares/waiting"); !slices.Equal(got, sorted(auto.ID, refused.ID)) {
		t.Error("waiting:", got)
	}
	p.friend.want(404, "GET", "/shared/items/"+auto.ID, nil)

	version := p.owner.item(auto.ID).Version
	p.answer(auto.ID, "trip", true)
	p.answer(refused.ID, "trip", false)
	p.sees(mine.ID, auto.ID)
	if v := p.owner.item(auto.ID); v.Version != version || len(v.Ask) != 0 {
		t.Error("an answer is not an edit:", v.Version, version, v.Ask)
	}
	// No stays No after a retag
	check(t, p.a.Jobs.Retag(p.ownerID, refused.ID))
	p.owner.settled(refused.ID)
	p.add(refused.ID, "trip")
	p.automatic(refused.ID, func(it *store.Item) { it.SetRuleTags([]string{"note", "trip"}) })
	p.sees(mine.ID, auto.ID)
	if v := p.owner.item(refused.ID); len(v.Ask) != 0 {
		t.Error("asked again:", v.Ask)
	}
	if got := p.preview("trip"); len(got.Shared) != 2 || len(got.Waiting) != 1 || !got.Waiting[0].No || got.Waiting[0].Title != "Refused" {
		t.Errorf("preview: %+v", got)
	}
	// keeping a tag in an edit changes nothing
	p.retag(refused.ID, "trip", "more")
	p.sees(mine.ID, auto.ID)

	// removed, then added automatically: it waits again
	ruled := p.note(p.owner, "Ruled")
	p.automatic(ruled.ID, func(it *store.Item) { it.SetRuleTags([]string{"trip"}) })
	p.answer(ruled.ID, "trip", true)
	p.sees(mine.ID, auto.ID, ruled.ID)
	p.automatic(ruled.ID, func(it *store.Item) { it.SetRuleTags(nil) })
	p.automatic(ruled.ID, func(it *store.Item) { it.SetRuleTags([]string{"trip"}) })
	p.sees(mine.ID, auto.ID)
	if got := asks(p.owner.item(ruled.ID)); !slices.Equal(got, []string{"trip:friend"}) {
		t.Error("after coming back:", got)
	}

	// a tag the user adds, and a new post with it, share at once
	p.retag(ruled.ID, "other")
	p.retag(ruled.ID, "trip")
	later := p.note(p.owner, "Later", "trip")
	p.sees(mine.ID, auto.ID, ruled.ID, later.ID)

	// a tag typed into item.md by hand waits, and one removed by hand ends the share at once
	hand := p.note(p.owner, "Hand", "home")
	edit := func(id, old, new string) {
		paths, err := filepath.Glob(filepath.Join(p.w.data, p.ownerID, "items", "*", "*", id, "item.md"))
		check(t, err)
		data, err := os.ReadFile(paths[0])
		check(t, err)
		check(t, os.WriteFile(paths[0], []byte(strings.Replace(string(data), old, new, 1)), 0o600))
	}
	edit(hand.ID, `"home"`, `"home","trip"`)
	p.friend.want(404, "GET", "/shared/items/"+hand.ID, nil)
	if got := asks(p.owner.item(hand.ID)); !slices.Equal(got, []string{"trip:friend"}) {
		t.Error("typed by hand:", got)
	}
	edit(later.ID, `"trip",`, ``)
	p.friend.want(404, "GET", "/shared/items/"+later.ID, nil)
	p.sees(mine.ID, auto.ID, ruled.ID)

	// "Share these too": exactly the ids shown
	var after preview
	other := p.note(p.friend, "Friend's own")
	if status := p.owner.call("POST", "/tag-shares/trip", map[string]any{"ids": []string{refused.ID, other.ID, later.ID, "nothing"}}, &after); status != 200 {
		t.Fatal("share these too:", status)
	}
	p.sees(mine.ID, auto.ID, ruled.ID, refused.ID)
	if len(after.Waiting) != 1 || after.Waiting[0].ID != hand.ID {
		t.Errorf("still waiting: %+v", after.Waiting)
	}
}

// An item saved before this version has no ownTags, and an index made before has
// no table for them.
func TestShareOldData(t *testing.T) {
	p := newParty(t)
	old := p.note(p.owner, "Old", "trip")
	p.shareTag("trip")
	p.sees(old.ID)
	paths, err := filepath.Glob(filepath.Join(p.w.data, p.ownerID, "items", "*", "*", old.ID, "state.json"))
	check(t, err)
	var state map[string]any
	data, err := os.ReadFile(paths[0])
	check(t, err)
	check(t, json.Unmarshal(data, &state))
	delete(state, "ownTags")
	data, err = json.Marshal(state)
	check(t, err)
	check(t, os.WriteFile(paths[0], data, 0o600))
	_, err = p.a.Store.Rescan("")
	check(t, err)
	p.sees()
	if got := asks(p.owner.item(old.ID)); !slices.Equal(got, []string{"trip:friend"}) {
		t.Error("old data:", got)
	}
}

func TestShareFollowsTagChanges(t *testing.T) {
	p := newParty(t)
	one := p.note(p.owner, "One", "a")
	two := p.note(p.owner, "Two")
	p.add(two.ID, "a")
	p.shareTag("a")
	p.answer(two.ID, "a", false)
	p.sees(one.ID)

	rename := func(old, new string) {
		t.Helper()
		p.owner.want(200, "PATCH", "/tags/"+old, map[string]string{"name": new})
	}
	shares := func() []string {
		t.Helper()
		var out struct{ Tags []struct{ Name string } }
		p.owner.call("GET", "/shares", nil, &out)
		names := []string{}
		for _, tag := range out.Tags {
			names = append(names, tag.Name)
		}
		return names
	}
	rename("a", "b")
	p.sees(one.ID)
	if got := shares(); !slices.Equal(got, []string{"b"}) {
		t.Error("after renaming:", got)
	}
	if got := p.preview("b"); len(got.Waiting) != 1 || !got.Waiting[0].No {
		t.Errorf("No moves along: %+v", got.Waiting)
	}

	// merging into a shared tag shares nothing new
	moved := p.note(p.owner, "Moved", "m")
	both := p.note(p.owner, "Both", "m", "b")
	auto := p.note(p.owner, "Auto", "m")
	p.add(auto.ID, "b")
	rename("m", "b")
	p.sees(one.ID, both.ID)
	if got := asks(p.owner.item(moved.ID)); !slices.Equal(got, []string{"b:friend"}) {
		t.Error("merged:", got)
	}

	// merging a shared tag into another ends its shares
	p.note(p.owner, "Other", "o")
	rename("b", "o")
	p.sees()
	if got := shares(); len(got) != 0 {
		t.Error("after merging away:", got)
	}

	// a tag that only has a share counts as in use
	p.shareTag("empty")
	p.shareTag("o")
	rename("o", "empty")
	p.sees()
	if got := shares(); !slices.Equal(got, []string{"empty"}) {
		t.Error("merged into a shared name:", got)
	}

	// a shared tag without items can be renamed and deleted
	p.shareTag("gone")
	rename("gone", "new")
	if got := shares(); !slices.Equal(got, []string{"empty", "new"}) {
		t.Error("renamed without items:", got)
	}
	p.owner.want(200, "DELETE", "/tags/new", nil)
	p.owner.want(404, "DELETE", "/tags/new", nil)

	// delete ends the shares
	p.owner.want(200, "DELETE", "/tags/empty", nil)
	p.note(p.owner, "Again", "empty")
	p.sees()
	if got := shares(); len(got) != 0 {
		t.Error("after deleting:", got)
	}

	// a private tag merged into a shared one makes that private and ends its shares
	kept := p.note(p.owner, "Kept", "open")
	p.shareTag("open")
	p.sees(kept.ID)
	p.note(p.owner, "Secret", "secret")
	p.owner.want(200, "POST", "/private/pin", map[string]string{"pin": "2468"})
	p.owner.want(200, "PUT", "/private/tags/secret", nil)
	p.owner.want(200, "POST", "/private/unlock", map[string]string{"pin": "2468"})
	rename("secret", "open")
	p.sees()
	if p.a.accounts.TagShared(p.ownerID, "open") {
		t.Error("a private tag is still shared")
	}
}

func TestSharedAccess(t *testing.T) {
	p := newParty(t)
	var made store.View
	p.owner.call("POST", "/items", map[string]string{"url": p.w.address + "/post"}, &made)
	item := p.owner.settled(made.ID)
	p.retag(item.ID, append(item.Tags, "trip", "unshared")...)
	p.shareTag("trip")
	p.shareTag("site.example") // automatic on this item, so it must not be named
	p.sees(item.ID)

	var shared map[string]any
	if status := p.friend.call("GET", "/shared/items/"+item.ID, nil, &shared); status != 200 {
		t.Fatal(status)
	}
	fields := []string{"created", "id", "kind", "media", "owner", "site", "tags", "text", "title", "updated", "url"}
	if got := slices.Sorted(maps.Keys(shared)); !slices.Equal(got, fields) {
		t.Error("fields:", got)
	}
	if tags, _ := json.Marshal(shared["tags"]); string(tags) != `["trip"]` {
		t.Error("tags:", string(tags))
	}
	var list struct {
		Items  []map[string]any
		People []struct{ ID, Name string }
	}
	p.friend.call("GET", "/shared?from="+p.ownerID, nil, &list)
	if len(list.Items) != 1 || !slices.Equal(slices.Sorted(maps.Keys(list.Items[0])), fields) || len(list.People) != 1 || list.People[0].Name != "owner" {
		t.Errorf("list: %+v", list)
	}
	if got := p.friend.ids("/shared?from=" + p.thirdID); len(got) != 0 {
		t.Error("from another:", got)
	}

	media := "/shared/media/" + item.ID + "/m1"
	_, missing := p.friend.raw("/api/v1/shared/items/01JAAAAAAAAAAAAAAAAAAAAAAA")
	filesOf := func(c *client, id string, status int) {
		t.Helper()
		media, thumb := "/shared/media/"+id+"/m1", "/shared/thumb/"+id+"/m1"
		for _, path := range []string{"/api/v1/shared/items/" + id, media, thumb, "/api/v1" + media, "/api/v1" + thumb} {
			got, body := c.raw(path)
			if got != status {
				t.Error(path, got, "want", status)
			}
			if status == 404 && body != missing {
				t.Error(path, "answers differently from an unknown id:", body)
			}
		}
	}
	files := func(c *client, status int) {
		t.Helper()
		filesOf(c, item.ID, status)
	}
	files(p.friend, 200)
	files(p.third, 404)
	if got := p.third.ids("/shared"); len(got) != 0 {
		t.Error("a third person:", got)
	}
	if _, header, _ := p.friend.get(media, ""); header.Get("Cache-Control") != "private, no-cache" ||
		header.Get("Content-Security-Policy") != "sandbox" || header.Get("X-Content-Type-Options") != "nosniff" {
		t.Error("headers:", header)
	}

	// no route of the owner answers for someone else
	p.friend.want(200, "POST", "/private/pin", map[string]string{"pin": "1357"})
	path := "/items/" + item.ID
	for _, call := range [][2]string{{"GET", path}, {"PATCH", path}, {"DELETE", path}, {"DELETE", path + "?forever=1"}, {"POST", path + "/restore"},
		{"POST", path + "/fetch"}, {"DELETE", path + "/media/m1"}, {"POST", path + "/media/m1/restore"}, {"PUT", path + "/private"},
		{"DELETE", path + "/private"}, {"GET", path + "/shares"}, {"PUT", path + "/shares/" + p.thirdID}, {"DELETE", path + "/shares/" + p.thirdID},
		{"PUT", path + "/shares/nobody"}, {"POST", path + "/share-answer"}, {"GET", "/media/" + item.ID + "/m1"}, {"GET", "/thumb/" + item.ID + "/m1"}} {
		p.friend.want(404, call[0], call[1], map[string]any{})
	}
	p.friend.want(404, "POST", "/uploads", map[string]any{"itemId": item.ID, "name": "a", "size": 3})
	for _, root := range []string{"/media/", "/thumb/"} {
		if status, _ := p.friend.raw(root + item.ID + "/m1"); status != 404 {
			t.Error(root, status)
		}
	}

	stopped := func(what string, stop, again func()) {
		t.Helper()
		stop()
		t.Log(what)
		files(p.friend, 404)
		p.sees()
		again()
		files(p.friend, 200)
	}
	stopped("stopped share",
		func() { p.owner.want(200, "DELETE", "/tag-shares/"+p.friendID+"/trip", nil) },
		func() { p.shareTag("trip") })
	stopped("trash",
		func() { p.owner.want(200, "DELETE", path, nil) },
		func() { p.owner.want(200, "POST", path+"/restore", nil) })
	p.owner.want(200, "POST", "/private/pin", map[string]string{"pin": "2468"})
	p.owner.want(200, "POST", "/private/unlock", map[string]string{"pin": "2468"})
	stopped("private item",
		func() { p.owner.want(200, "PUT", path+"/private", nil) },
		func() { p.owner.want(200, "DELETE", path+"/private", nil) })
	stopped("private tag",
		func() { p.owner.want(200, "PUT", "/private/tags/unshared", nil) },
		func() { p.owner.want(200, "DELETE", "/private/tags/unshared", nil) })
	disable := func(id string, off bool) {
		t.Helper()
		p.owner.want(200, "PATCH", "/users/"+id, map[string]any{"disabled": off})
	}
	login := func() {
		t.Helper()
		p.friend.want(200, "POST", "/login", map[string]string{"name": "friend", "password": "another-password"})
	}
	disable(p.friendID, true)
	files(p.friend, 401) // sign-in is refused before anything about sharing
	if len(p.a.accounts.Grants(p.friendID)) != 0 || len(p.owner.item(item.ID).SharedWith) != 0 {
		t.Error("shared with a disabled person")
	}
	p.owner.want(404, "PUT", path+"/shares/"+p.friendID, nil)
	p.owner.want(404, "PUT", "/tag-shares/"+p.friendID+"/trip", nil)
	disable(p.friendID, false)
	login()
	files(p.friend, 200)
	p.owner.want(404, "PUT", path+"/shares/"+p.ownerID, nil)
	p.owner.want(404, "PUT", path+"/shares/nobody", nil)

	// a disabled owner
	var saved store.View
	p.third.call("POST", "/items", map[string]string{"url": p.w.address + "/third"}, &saved)
	theirs := p.third.settled(saved.ID)
	p.third.want(200, "PUT", "/items/"+theirs.ID+"/shares/"+p.friendID, nil)
	p.sees(item.ID, theirs.ID)
	filesOf(p.friend, theirs.ID, 200)
	disable(p.thirdID, true)
	p.sees(item.ID)
	filesOf(p.friend, theirs.ID, 404)
	disable(p.thirdID, false)
	p.sees(item.ID, theirs.ID)
	filesOf(p.friend, theirs.ID, 200)
}

// The shares are read back from the database, not only kept in memory.
func TestSharesSurviveARestart(t *testing.T) {
	p := newParty(t)
	direct := p.note(p.owner, "Direct")
	tagged := p.note(p.owner, "Tagged", "a")
	stopped := p.note(p.owner, "Stopped", "s")
	p.owner.want(200, "PUT", "/items/"+direct.ID+"/shares/"+p.friendID, nil)
	p.shareTag("a")
	p.owner.want(200, "PATCH", "/tags/a", map[string]string{"name": "b"})
	p.shareTag("s")
	p.sees(direct.ID, tagged.ID, stopped.ID)
	p.owner.want(200, "DELETE", "/tag-shares/"+p.friendID+"/s", nil)
	p.sees(direct.ID, tagged.ID)

	p.a.Disconnect()
	p.server.Close()
	p.a.Close()
	p.a, p.server = p.w.open()
	p.owner.base, p.friend.base = p.server.URL, p.server.URL
	p.sees(direct.ID, tagged.ID)
}

func TestShareNamesNothingHidden(t *testing.T) {
	p := newParty(t)
	open := p.note(p.owner, "Open", "trip")
	own := p.note(p.owner, "HiddenOwn", "trip", "p")
	waits := p.note(p.owner, "HiddenWaits", "p")
	p.add(waits.ID, "trip")
	direct := p.note(p.owner, "HiddenDirect", "p")
	p.shareTag("trip")
	p.owner.want(200, "PUT", "/items/"+direct.ID+"/shares/"+p.friendID, nil)
	p.owner.want(200, "PUT", "/items/"+open.ID+"/shares/"+p.friendID, nil)
	p.sees(open.ID, own.ID, direct.ID)
	p.owner.want(200, "POST", "/private/pin", map[string]string{"pin": "2468"})
	p.owner.want(200, "PUT", "/private/tags/p", nil)
	p.sees(open.ID)

	for _, path := range []string{"/shares", "/shares/waiting", "/tag-shares/trip", "/tag-shares/p"} {
		status, body := p.owner.raw("/api/v1" + path)
		if status != 200 || strings.Contains(body, "Hidden") || strings.Contains(body, direct.ID) || strings.Contains(body, waits.ID) {
			t.Error(path, status, body)
		}
	}
	p.owner.want(409, "PUT", "/tag-shares/"+p.friendID+"/p", nil)
	p.owner.want(403, "PUT", "/items/"+direct.ID+"/shares/"+p.friendID, nil)
	var after preview
	p.owner.call("POST", "/tag-shares/trip", map[string]any{"ids": []string{waits.ID}}, &after)
	p.owner.want(200, "POST", "/private/unlock", map[string]string{"pin": "2468"})
	p.owner.want(409, "PUT", "/items/"+direct.ID+"/shares/"+p.friendID, nil)
	p.owner.want(409, "POST", "/items/"+waits.ID+"/share-answer", map[string]any{"tag": "trip", "share": true})
	if v := p.owner.item(waits.ID); len(v.Ask)+len(v.SharedWith) != 0 {
		t.Error("asked about a hidden item:", v.Ask, v.SharedWith)
	}

	// deleting the private tag marks its items, which ends their direct shares
	p.owner.want(200, "DELETE", "/tags/p", nil)
	p.owner.want(200, "DELETE", "/items/"+direct.ID+"/private", nil)
	p.owner.want(200, "DELETE", "/items/"+waits.ID+"/private", nil)
	p.sees(open.ID)
	if got := asks(p.owner.item(waits.ID)); !slices.Equal(got, []string{"trip:friend"}) {
		t.Error("the bulk answer reached a hidden item:", got)
	}
	// marking an item private ends its direct share for good
	p.owner.want(200, "PUT", "/items/"+open.ID+"/private", nil)
	p.owner.want(200, "DELETE", "/items/"+open.ID+"/private", nil)
	p.owner.want(200, "DELETE", "/tag-shares/"+p.friendID+"/trip", nil)
	p.sees()

	// permanent delete removes the shares
	p.owner.want(200, "PUT", "/items/"+open.ID+"/shares/"+p.friendID, nil)
	p.owner.want(200, "DELETE", "/items/"+open.ID, nil)
	if len(p.a.accounts.SharedTargets(p.ownerID, accounts.ShareItem)) != 1 {
		t.Error("Trash keeps the share")
	}
	p.owner.want(200, "DELETE", "/items/"+open.ID+"?forever=1", nil)
	if got := p.a.accounts.SharedTargets(p.ownerID, accounts.ShareItem); len(got) != 0 {
		t.Error("shares of a deleted item:", got)
	}
}

// listen returns the live events of one person as "name data".
func (p *party) listen(c *client) <-chan string {
	response, err := c.http.Get(p.server.URL + "/api/v1/events")
	check(p.t, err)
	p.t.Cleanup(func() { response.Body.Close() })
	out := make(chan string, 1000)
	go func() {
		lines := bufio.NewScanner(response.Body)
		lines.Buffer(nil, 1<<20)
		name := ""
		for lines.Scan() {
			if rest, ok := strings.CutPrefix(lines.Text(), "event: "); ok {
				name = rest
			} else if data, ok := strings.CutPrefix(lines.Text(), "data: "); ok {
				out <- name + " " + data
			}
		}
		close(out)
	}()
	return out
}

func TestSharedEvent(t *testing.T) {
	p := newParty(t)
	item := p.note(p.owner, "Item", "trip")
	friend, third := p.listen(p.friend), p.listen(p.third)
	told := func(what string, do func()) {
		t.Helper()
		for len(friend) > 0 {
			<-friend
		}
		do()
		select {
		case event := <-friend:
			if event != "shared {}" {
				t.Error(what, event)
			}
		case <-time.After(3 * time.Second):
			t.Error("no event after", what)
		}
		// let the other events of the same change arrive
		<-time.After(50 * time.Millisecond)
	}
	path := "/items/" + item.ID
	told("share", func() { p.owner.want(200, "PUT", path+"/shares/"+p.friendID, nil) })
	told("edit", func() {
		p.owner.want(200, "PATCH", path, map[string]any{"version": p.owner.item(item.ID).Version, "title": "New"})
	})
	told("trash", func() { p.owner.want(200, "DELETE", path, nil) })
	told("restore", func() { p.owner.want(200, "POST", path+"/restore", nil) })
	told("stop", func() { p.owner.want(200, "DELETE", path+"/shares/"+p.friendID, nil) })
	told("tag share", func() { p.shareTag("trip") })
	told("answer", func() { p.answer(item.ID, "trip", false) })
	p.owner.want(200, "POST", "/private/pin", map[string]string{"pin": "2468"})
	told("private tag", func() { p.owner.want(200, "PUT", "/private/tags/trip", nil) })
	p.owner.want(200, "POST", "/private/unlock", map[string]string{"pin": "2468"})
	p.owner.want(200, "DELETE", "/private/tags/trip", nil)
	p.owner.want(200, "PUT", path+"/shares/"+p.friendID, nil)
	told("private item", func() { p.owner.want(200, "PUT", path+"/private", nil) })
	p.owner.want(200, "DELETE", path+"/private", nil)
	p.owner.want(200, "PUT", path+"/shares/"+p.friendID, nil)
	p.owner.want(200, "DELETE", path, nil)
	told("delete", func() { p.owner.want(200, "DELETE", path+"?forever=1", nil) })

	// the third person's own note arrives after anything sent before it
	p.note(p.third, "Own")
	for event := range third {
		if strings.HasPrefix(event, "shared") {
			t.Error("the third person was told")
		}
		if strings.HasPrefix(event, "item") {
			break
		}
	}
	if status, _ := p.third.raw("/api/v1/shared"); status != http.StatusOK {
		t.Error(status)
	}
}
