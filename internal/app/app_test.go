package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"keepit/internal/guard"
	"keepit/internal/store"
)

// The plugin for site.example. It waits while a file "hold" exists, fails while
// "broken" does, and counts its runs.
const script = `#!/bin/sh
dir=$(dirname "$0")
echo run >> "$dir/runs"
while [ -e "$dir/hold" ]; do sleep 0.05; done
[ -e "$dir/broken" ] && { echo '{"error":"The site is having a rest."}'; exit 0; }
printf '{"title":"Fetched title","text":"Fetched text","media":[{"type":"image","url":"%s"}]}' "$(cat "$dir/image")"
`

type world struct {
	t       *testing.T
	site    *httptest.Server
	data    string
	config  string
	plugin  string
	address string
}

func newWorld(t *testing.T) *world {
	w := &world{t: t, data: filepath.Join(t.TempDir(), "data"), config: filepath.Join(t.TempDir(), "config")}
	w.plugin = filepath.Join(w.config, "plugins", "example")
	picture := image.NewRGBA(image.Rect(0, 0, 300, 200))
	picture.Set(5, 5, color.White)
	var encoded bytes.Buffer
	check(t, png.Encode(&encoded, picture))
	w.site = httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, _ *http.Request) {
		out.Header().Set("Content-Type", "image/png")
		out.Write(encoded.Bytes())
	}))
	t.Cleanup(w.site.Close)
	u, _ := url.Parse(w.site.URL)
	w.address = "http://site.example:" + u.Port()
	check(t, os.MkdirAll(w.data, 0o700))
	check(t, os.MkdirAll(w.plugin, 0o700))
	w.put("image", w.address+"/picture.png")
	w.put("manifest.json", `{"name":"example","hosts":["site.example"],"returns":["text"],"command":["sh","{dir}/run.sh"],"timeoutSeconds":20}`)
	w.put("run.sh", script)
	return w
}

func (w *world) put(name, content string) {
	check(w.t, os.WriteFile(filepath.Join(w.plugin, name), []byte(content), 0o700))
}

func (w *world) drop(name string) { check(w.t, os.Remove(filepath.Join(w.plugin, name))) }

func (w *world) runs() int {
	data, _ := os.ReadFile(filepath.Join(w.plugin, "runs"))
	return strings.Count(string(data), "run")
}

func (w *world) open() (*App, *httptest.Server) {
	u, _ := url.Parse(w.site.URL)
	a, err := New(Config{Data: w.data, Config: w.config, Version: "test", Self: "/bin/false", Guard: []guard.Option{
		guard.AllowForTest(u.Host),
		guard.ResolverForTest(func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		})}})
	check(w.t, err)
	a.Jobs.Delays = []time.Duration{10 * time.Millisecond, 20 * time.Millisecond}
	check(w.t, a.Start())
	return a, httptest.NewServer(a.Handler)
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

type client struct {
	t    *testing.T
	base string
	http http.Client
}

func newClient(t *testing.T, base string) *client {
	jar, _ := cookiejar.New(nil)
	return &client{t: t, base: base, http: http.Client{Jar: jar}}
}

// call sends JSON, or raw bytes, and decodes the answer.
func (c *client) call(method, path string, body, out any) int {
	c.t.Helper()
	raw, isRaw := body.([]byte)
	if !isRaw && body != nil {
		raw, _ = json.Marshal(body)
	}
	r, err := http.NewRequest(method, c.base+"/api/v1"+path, bytes.NewReader(raw))
	check(c.t, err)
	r.Header.Set("X-KeepIt", "1")
	r.Header.Set("Content-Type", "application/json")
	response, err := c.http.Do(r)
	check(c.t, err)
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	check(c.t, err)
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			c.t.Fatalf("%s %s: %v: %.200s", method, path, err, data)
		}
	}
	return response.StatusCode
}

func (c *client) item(id string) store.View {
	c.t.Helper()
	var v store.View
	if status := c.call("GET", "/items/"+id, nil, &v); status != 200 {
		c.t.Fatal("item:", status)
	}
	return v
}

// settled waits until every part of an item has ended.
func (c *client) settled(id string) store.View {
	c.t.Helper()
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); <-time.After(20 * time.Millisecond) {
		v := c.item(id)
		if !slices.ContainsFunc(v.Jobs, func(p store.JobView) bool { return p.State == store.Waiting || p.State == store.Running }) {
			return v
		}
	}
	c.t.Fatalf("still busy: %+v", c.item(id).Jobs)
	return store.View{}
}

func state(v store.View, part string) (string, string) {
	for _, p := range v.Jobs {
		if p.Part == part {
			return p.State, p.Message
		}
	}
	return "", ""
}

var person = map[string]string{"name": "owner", "password": "a-good-password"}

func (c *client) setup() {
	c.t.Helper()
	if status := c.call("POST", "/setup", person, nil); status != 200 && status != 201 {
		c.t.Fatal("setup:", status)
	}
}

func (w *world) wait(what string, done func() bool) {
	w.t.Helper()
	for end := time.Now().Add(10 * time.Second); !done(); <-time.After(10 * time.Millisecond) {
		if time.Now().After(end) {
			w.t.Fatal("waited too long for " + what)
		}
	}
}

func TestSaveALink(t *testing.T) {
	w := newWorld(t)
	a, server := w.open()
	defer a.Close()
	defer server.Close()
	c := newClient(t, server.URL)
	c.setup()
	var made, again store.View
	if status := c.call("POST", "/items", map[string]string{"url": w.address + "/post"}, &made); status != 201 {
		t.Fatal(status)
	}
	v := c.settled(made.ID)
	if v.Title != "Fetched title" || v.Text != "Fetched text" || len(v.Media) != 1 || v.Media[0].Type != "image" || v.Media[0].Thumb == "" {
		t.Fatalf("%+v", v)
	}
	if !slices.Contains(v.Tags, "image") || !slices.Contains(v.Tags, "site.example") {
		t.Error("type and site tags:", v.Tags)
	}
	if status := c.call("POST", "/items", map[string]string{"url": w.address + "/post?utm_source=x"}, &again); status != 200 || again.ID != made.ID || !again.Existing {
		t.Error("the same address made a second item", status)
	}
}

func TestTwoRetriesThenAReason(t *testing.T) {
	w := newWorld(t)
	w.put("broken", "")
	a, server := w.open()
	defer a.Close()
	defer server.Close()
	c := newClient(t, server.URL)
	c.setup()
	var made store.View
	c.call("POST", "/items", map[string]string{"url": w.address + "/post"}, &made)
	v := c.settled(made.ID)
	if s, message := state(v, "text"); s != store.Failed || message != "The site is having a rest." || w.runs() != 3 {
		t.Fatal(s, message, w.runs())
	}
	w.drop("broken")
	c.call("POST", "/items/"+made.ID+"/fetch", map[string][]string{"parts": {"text"}}, nil)
	if v = c.settled(made.ID); v.Text != "Fetched text" {
		t.Fatalf("try again: %+v", v)
	}
}

func TestQueueSurvivesRestartAndKeepsEdits(t *testing.T) {
	w := newWorld(t)
	w.put("hold", "")
	a, server := w.open()
	c := newClient(t, server.URL)
	c.setup()
	var made store.View
	c.call("POST", "/items", map[string]string{"url": w.address + "/post"}, &made)
	w.wait("the plugin to start", func() bool { return w.runs() == 1 })
	v := c.item(made.ID)
	if status := c.call("PATCH", "/items/"+made.ID, map[string]any{"version": v.Version, "title": "My own title"}, nil); status != 200 {
		t.Fatal(status)
	}
	server.Close()
	a.Close()
	w.drop("hold")

	a, server = w.open()
	defer a.Close()
	defer server.Close()
	c = newClient(t, server.URL)
	c.call("POST", "/login", person, nil)
	if v = c.settled(made.ID); v.Title != "My own title" || v.Text != "Fetched text" || len(v.Media) != 1 {
		t.Fatalf("%+v", v)
	}
}

func TestUploadResumesAndServesRanges(t *testing.T) {
	w := newWorld(t)
	a, server := w.open()
	defer a.Close()
	defer server.Close()
	c := newClient(t, server.URL)
	c.setup()
	var note store.View
	c.call("POST", "/items", map[string]string{"title": "Files"}, &note)
	content := bytes.Repeat([]byte("KeepIt upload test. "), 50_000)
	half := len(content) / 2
	var up struct{ ID string }
	c.call("POST", "/uploads", map[string]any{"itemId": note.ID, "name": "data.bin", "size": len(content)}, &up)
	var at struct {
		Offset int
		Item   *store.View
	}
	if status := c.call("PUT", "/uploads/"+up.ID+"?offset=0", content[:half], &at); status != 200 || at.Offset != half {
		t.Fatal(status, at.Offset)
	}
	if status := c.call("PUT", "/uploads/"+up.ID+"?offset=5", content[5:], &at); status != 409 || at.Offset != half {
		t.Fatal("wrong offset:", status, at.Offset)
	}
	if c.call("GET", "/uploads/"+up.ID, nil, &at); at.Offset != half {
		t.Fatal("resume at", at.Offset)
	}
	if status := c.call("PUT", fmt.Sprintf("/uploads/%s?offset=%d", up.ID, half), content[half:], &at); status != 200 || at.Item == nil || len(at.Item.Media) != 1 {
		t.Fatal(status, at)
	}
	path := at.Item.Media[0].URL
	fetch := func(header string) (int, []byte) {
		r, _ := http.NewRequest("GET", server.URL+path, nil)
		if header != "" {
			r.Header.Set("Range", header)
		}
		response, err := c.http.Do(r)
		check(t, err)
		defer response.Body.Close()
		data, err := io.ReadAll(response.Body)
		check(t, err)
		return response.StatusCode, data
	}
	if status, data := fetch(""); status != 200 || sha256.Sum256(data) != sha256.Sum256(content) {
		t.Error("the file changed on its way", status, len(data))
	}
	if status, data := fetch("bytes=100-199"); status != 206 || !bytes.Equal(data, content[100:200]) {
		t.Error("range:", status, len(data))
	}

	var me struct{ User struct{ ID string } }
	c.call("GET", "/me", nil, &me)
	if status := c.call("PATCH", "/users/"+me.User.ID, map[string]any{"storageLimit": len(content) + 1000}, nil); status != 200 {
		t.Fatal("storage limit:", status)
	}
	if status := c.call("POST", "/uploads", map[string]any{"itemId": note.ID, "name": "more.bin", "size": 500_000}, nil); status != 413 {
		t.Error("over the storage limit:", status)
	}
}

func TestPeopleAreSeparate(t *testing.T) {
	w := newWorld(t)
	a, server := w.open()
	defer a.Close()
	defer server.Close()
	owner := newClient(t, server.URL)
	owner.setup()
	var made store.View
	owner.call("POST", "/items", map[string]string{"url": w.address + "/post"}, &made)
	made = owner.settled(made.ID)
	var up struct{ ID string }
	owner.call("POST", "/uploads", map[string]any{"itemId": made.ID, "name": "a", "size": 10}, &up)
	var invite struct{ Code, URL string }
	if status := owner.call("POST", "/invites", nil, &invite); status > 201 {
		t.Fatal("invite:", status)
	}
	code := invite.Code
	if code == "" {
		code = invite.URL[strings.LastIndex(invite.URL, "/")+1:]
	}
	guest := newClient(t, server.URL)
	if status := guest.call("POST", "/invites/"+code, map[string]string{"name": "guest", "password": "another-password"}, nil); status > 201 {
		t.Fatal("accept:", status)
	}
	media := strings.TrimPrefix(made.Media[0].URL, "/api/v1")
	thumb := strings.TrimPrefix(made.Media[0].Thumb, "/api/v1")
	for _, call := range [][2]string{{"GET", "/items/" + made.ID}, {"DELETE", "/items/" + made.ID}, {"POST", "/items/" + made.ID + "/fetch"},
		{"POST", "/items/" + made.ID + "/restore"}, {"DELETE", "/items/" + made.ID + "/media/m1"}, {"GET", media}, {"GET", thumb},
		{"GET", "/uploads/" + up.ID}, {"PUT", "/uploads/" + up.ID + "?offset=0"}} {
		if status := guest.call(call[0], call[1], map[string]string{}, nil); status != 404 {
			t.Error(call, status)
		}
	}
	if status := guest.call("PATCH", "/items/"+made.ID, map[string]any{"version": made.Version, "title": "x"}, nil); status != 404 {
		t.Error("edit:", status)
	}
	for _, path := range []string{"/items", "/items?q=Fetched", "/items?trash=1"} {
		var list struct{ Total int }
		if guest.call("GET", path, nil, &list); list.Total != 0 {
			t.Error(path, list.Total)
		}
	}
	if status := guest.call("GET", "/settings", nil, nil); status != 403 {
		t.Error("settings:", status)
	}
	stranger := newClient(t, server.URL)
	for _, path := range []string{"/items", "/items/" + made.ID, media, "/events", "/me"} {
		if status := stranger.call("GET", path, nil, nil); status != 401 {
			t.Error("not signed in:", path, status)
		}
	}
	if v := owner.item(made.ID); v.Title != "Fetched title" || len(v.Media) != 1 {
		t.Errorf("the item changed: %+v", v)
	}
}
