package app

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"keepit/internal/store"
	"keepit/internal/transfer"
)

const pngHead = "\x89PNG\r\n\x1a\nnot really a picture"

// zipOf makes a zip with the given names and contents, in this order.
func zipOf(t *testing.T, files ...string) []byte {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for i := 0; i < len(files); i += 2 {
		f, err := w.Create(files[i])
		check(t, err)
		_, err = f.Write([]byte(files[i+1]))
		check(t, err)
	}
	check(t, w.Close())
	return b.Bytes()
}

// upload sends a file to import and waits for the end of the import.
func (c *client) upload(file []byte, video string) transfer.Status {
	c.t.Helper()
	var s transfer.Status
	if status := c.call("POST", "/import"+video, file, &s); status != http.StatusAccepted {
		c.t.Fatalf("import: %d %+v", status, s)
	}
	return c.imported()
}

func (c *client) imported() transfer.Status {
	c.t.Helper()
	var s transfer.Status
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); <-time.After(20 * time.Millisecond) {
		c.call("GET", "/import", nil, &s)
		if s.State != transfer.Running {
			return s
		}
	}
	c.t.Fatalf("still importing: %+v", s)
	return s
}

func counts(s transfer.Status) [4]int { return [4]int{s.Added, s.Existing, s.Skipped, s.Failed} }

func (c *client) byTitle(title string) store.View {
	c.t.Helper()
	var l listing
	c.call("GET", "/items", nil, &l)
	for _, v := range l.Items {
		if v.Title == title {
			return c.item(v.ID)
		}
	}
	c.t.Fatal("no item with the title " + title)
	return store.View{}
}

func (w *world) keepZip() []byte {
	return zipOf(w.t,
		"Takeout/Notizen/list.json", `{"isTrashed":false,"title":"Shopping","listContent":[{"text":"Milk","isChecked":false},{"text":"Bread","isChecked":true}],
			"labels":[{"name":"Home"}],"annotations":[{"url":"https://shop.example/a","source":"WEBLINK"},{"url":"javascript:alert(1)"}],
			"createdTimestampUsec":1700000000123456,"userEditedTimestampUsec":1700000001000000}`,
		"Takeout/Notizen/list.html", "<p>ignored</p>",
		"Takeout/Notizen/pic.json", `{"isTrashed":false,"isArchived":true,"title":"Picture","textContent":"A drawing",
			"attachments":[{"filePath":"drawing.jpeg","mimetype":"image/jpeg"},{"filePath":"../../gone.png"}],"createdTimestampUsec":1700000000123456}`,
		"Takeout/Notizen/drawing.jpg", pngHead,
		"Takeout/Notizen/old.json", `{"isTrashed":true,"title":"Thrown away","textContent":"x","createdTimestampUsec":1700000002000000}`,
		"Takeout/Notizen/twin.json", `{"isTrashed":false,"title":"","textContent":"Made in the same instant","createdTimestampUsec":1700000000123456}`,
		"Takeout/Notizen/broken.json", `{"isTrashed":false,`,
		"Takeout/Notizen/odd.json", `{"isTrashed":false,"title":5,"createdTimestampUsec":1}`,
		"Takeout/Notizen/Labels.txt", "Home",
		"Takeout/other.json", `[1,2]`)
}

func TestImportKeep(t *testing.T) {
	w := newWorld(t)
	a, server := w.open()
	defer a.Close()
	defer server.Close()
	c := newClient(t, server.URL)
	c.setup()

	s := c.upload(w.keepZip(), "")
	if s.State != transfer.Done || s.Kind != "keep" || counts(s) != [4]int{3, 0, 1, 2} || s.Total != 6 || s.Done != 6 || len(s.Problems) != 3 {
		t.Fatalf("%+v", s)
	}
	if !slices.ContainsFunc(s.Problems, func(p transfer.Problem) bool { return p.Name == "Picture" && strings.Contains(p.Reason, "gone.png") }) {
		t.Fatalf("%+v", s.Problems)
	}
	list := c.byTitle("Shopping")
	if list.Text != "- [ ] Milk\n- [x] Bread\n\nhttps://shop.example/a" || list.Created.Unix() != 1700000000 ||
		!slices.Contains(list.Tags, "home") || !slices.Contains(list.Tags, "note") || !list.Complete {
		t.Fatalf("%+v", list)
	}
	picture := c.byTitle("Picture")
	if picture.Text != "A drawing" || len(picture.Media) != 1 || picture.Media[0].Type != "image" || picture.Media[0].Name != "drawing.png" {
		t.Fatalf("%+v", picture)
	}

	c.want(200, "PATCH", "/items/"+list.ID, map[string]any{"title": "Renamed", "text": "Rewritten", "version": list.Version})
	if s = c.upload(w.keepZip(), ""); counts(s) != [4]int{0, 3, 1, 2} {
		t.Fatalf("second time: %+v", s)
	}
	if ids := c.ids("/items"); len(ids) != 3 {
		t.Fatal(ids)
	}
	if left, _ := filepath.Glob(filepath.Join(w.data, "*", "tmp", "*")); len(left) != 0 {
		t.Error("left behind:", left)
	}

	for _, bad := range [][]byte{[]byte("PK\x03\x04 not a zip"), []byte("just words\nand more"), {0x1f, 0x8b, 8}, nil} {
		var answer struct {
			Error struct{ Code, Message string }
		}
		if status := c.call("POST", "/import", bad, &answer); status != 400 || answer.Error.Code != "bad_file" || answer.Error.Message == "" {
			t.Error(status, answer, string(bad))
		}
	}
	if s = c.imported(); counts(s) != [4]int{0, 3, 1, 2} {
		t.Error("a refused file must not lose the last result:", s)
	}
	if s = c.upload(zipOf(t, "Takeout/archive_browser.html", "x"), ""); s.State != transfer.Failed || !strings.Contains(s.Message, "No Google Keep notes") {
		t.Fatalf("%+v", s)
	}
}

const raindropHead = "\ufeffid,title,note,excerpt,url,folder,tags,created,cover,highlights,favorite\n"

func (w *world) raindropCSV() []byte {
	return []byte(raindropHead +
		`1,My own title,"First line` + "\n" + `second line",Short words,` + w.address + `/one,Reading,"go, home lab",2024-03-05T10:11:12.000Z,,Highlight: this,false` + "\n" +
		"2,Bad row,,,not-an-address,Unsorted,,,,,false\n" +
		"3,Torn \"quote,,,https://site.example/x,,,,,,\n" +
		"4,Second,,," + w.address + "/two,Unsorted,,2024-03-06T00:00:00Z,,,false\n")
}

func TestImportRaindrop(t *testing.T) {
	w := newWorld(t)
	a, server := w.open()
	defer a.Close()
	defer server.Close()
	c := newClient(t, server.URL)
	c.setup()
	note := "First line\nsecond line\n\nShort words\n\nHighlight: this"

	w.put("hold", "")
	s := c.upload(w.raindropCSV(), "")
	if s.State != transfer.Done || s.Kind != "raindrop" || counts(s) != [4]int{2, 0, 0, 2} || len(s.Problems) != 2 {
		t.Fatalf("%+v", s)
	}
	one := c.byTitle("My own title")
	if one.Text != note || one.Created.Format(time.RFC3339) != "2024-03-05T10:11:12Z" {
		t.Fatalf("before the fetch: %q %v", one.Text, one.Created)
	}
	w.drop("hold")
	one = c.settled(one.ID)
	video, _ := state(one, "video")
	if one.Text != note+"\n\n---\n\nFetched text" || one.Title != "My own title" || !one.Complete || video != store.None ||
		!slices.Contains(one.Tags, "go") || !slices.Contains(one.Tags, "home-lab") || !slices.Contains(one.Tags, "reading") {
		t.Fatalf("%+v", one)
	}
	two := c.settled(c.byTitle("Second").ID)
	if two.Text != "Fetched text" || slices.Contains(two.Tags, "unsorted") {
		t.Fatalf("%+v", two)
	}

	c.want(200, "PATCH", "/items/"+two.ID, map[string]any{"title": "Changed", "version": two.Version})
	c.want(200, "DELETE", "/items/"+one.ID, nil)
	if s = c.upload(w.raindropCSV(), ""); counts(s) != [4]int{0, 2, 0, 2} {
		t.Fatalf("second time, one in Trash: %+v", s)
	}
	if ids := c.ids("/items"); len(ids) != 1 {
		t.Fatal(ids)
	}
}

func TestRaindropNoteSurvivesFailedFetch(t *testing.T) {
	w := newWorld(t)
	a, server := w.open()
	c := newClient(t, server.URL)
	c.setup()
	w.put("broken", "")
	w.put("hold", "")
	c.upload([]byte("url,title,note\n"+w.address+"/one,Kept,My remark\n"+w.address+"/two,Mine,Old words\n"), "")
	kept, mine := c.byTitle("Kept"), c.byTitle("Mine")
	c.want(200, "PATCH", "/items/"+mine.ID, map[string]any{"text": "I changed this", "version": mine.Version})
	server.Close()
	a.Close() // a restart while the fetch is waiting

	w.drop("hold")
	a, server = w.open()
	defer a.Close()
	defer server.Close()
	c.base = server.URL
	c.want(200, "POST", "/login", person)
	kept = c.settled(kept.ID)
	if text, _ := state(kept, "text"); text != store.Failed || kept.Text != "My remark" {
		t.Fatalf("%+v", kept)
	}
	w.drop("broken")
	c.settled(mine.ID)
	var again store.View
	if status := c.call("POST", "/items/"+kept.ID+"/fetch", map[string]any{}, &again); status >= 300 {
		t.Fatal(status)
	}
	if kept = c.settled(kept.ID); kept.Text != "My remark\n\n---\n\nFetched text" {
		t.Fatalf("%q", kept.Text)
	}
	c.want(200, "POST", "/items/"+mine.ID+"/fetch", map[string]any{})
	if mine = c.settled(mine.ID); mine.Text != "I changed this" {
		t.Fatalf("%q", mine.Text)
	}
}

func TestImportOntoASavedAddress(t *testing.T) {
	w := newWorld(t)
	a, server := w.open()
	defer a.Close()
	defer server.Close()
	c := newClient(t, server.URL)
	c.setup()
	var made store.View
	c.call("POST", "/items", map[string]string{"url": w.address + "/post"}, &made)
	before := c.settled(made.ID)
	c.call("PATCH", "/items/"+made.ID, map[string]any{"version": before.Version, "title": "My title", "text": "My own words"}, &before)
	if before.Text != "My own words" {
		t.Fatalf("%+v", before)
	}
	runs := w.runs()
	s := c.upload([]byte("folder,url,title,note,tags,created\nWork,"+w.address+"/post,Other title,My remark,extra,1700000000\n"), "?video=1")
	v := c.settled(made.ID)
	if counts(s) != [4]int{0, 1, 0, 0} || v.Title != "My title" || v.Text != "My own words" || !v.Created.Equal(before.Created) ||
		!reflect.DeepEqual(v.Media, before.Media) || len(s.Problems) != 1 ||
		!slices.Contains(v.Tags, "extra") || !slices.Contains(v.Tags, "work") || w.runs() != runs {
		t.Fatalf("%+v %+v", s, v)
	}
}

func TestImportBrokenQuote(t *testing.T) {
	w := newWorld(t)
	a, server := w.open()
	defer a.Close()
	defer server.Close()
	c := newClient(t, server.URL)
	c.setup()
	s := c.upload([]byte("url,title\n"+w.address+"/one,Fine\n"+w.address+"/two,\"Never closed\n"+
		w.address+"/three,Lost\n"+w.address+"/four,Also lost\n"), "")
	if counts(s) != [4]int{1, 0, 0, 1} || !strings.HasPrefix(s.Problems[0].Name, "Lines 3 to ") ||
		!strings.Contains(s.Problems[0].Reason, "broken quote") {
		t.Fatalf("%+v", s)
	}
}

func TestImportVideoBox(t *testing.T) {
	w := newWorld(t)
	w.put("manifest.json", `{"name":"example","hosts":["site.example"],"returns":["text","video"],"command":["sh","{dir}/run.sh"],"timeoutSeconds":20}`)
	w.put("run.sh", "#!/bin/sh\necho run >> \"$(dirname \"$0\")/runs\"\necho '{\"title\":\"T\",\"text\":\"Words\",\"hasVideo\":true}'\n")
	a, server := w.open()
	defer a.Close()
	defer server.Close()
	c := newClient(t, server.URL)
	c.setup()
	c.upload([]byte("url,title\n"+w.address+"/one,Without\n"), "")
	c.settled(c.byTitle("Without").ID)
	if w.runs() != 1 {
		t.Fatal("box off, runs:", w.runs())
	}
	c.upload([]byte("url,title\n"+w.address+"/two,With\n"), "?video=1")
	c.settled(c.byTitle("With").ID)
	if w.runs() != 3 {
		t.Fatal("box on, runs:", w.runs())
	}
}

func export(c *client, token string) map[string]string {
	c.t.Helper()
	r, err := http.NewRequest("GET", c.base+"/api/v1/export", nil)
	check(c.t, err)
	who := c.http
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
		who = http.Client{}
	}
	response, err := who.Do(r)
	check(c.t, err)
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	check(c.t, err)
	if response.StatusCode != 200 || !strings.Contains(response.Header.Get("Content-Disposition"), "keepit-export-") {
		c.t.Fatal(response.StatusCode, string(data))
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	check(c.t, err)
	files := map[string]string{}
	for _, f := range z.File {
		if strings.Contains(f.Name, "/media/") && f.Method != zip.Store {
			c.t.Error("packed:", f.Name)
		}
		open, err := f.Open()
		check(c.t, err)
		content, err := io.ReadAll(open)
		check(c.t, err)
		open.Close()
		files[f.Name] = string(content)
	}
	return files
}

func names(files map[string]string) string {
	list := []string{}
	for name := range files {
		list = append(list, name)
	}
	slices.Sort(list)
	return strings.Join(list, "\n")
}

func TestExportAndPrivate(t *testing.T) {
	w := newWorld(t)
	a, server := w.open()
	defer a.Close()
	defer server.Close()
	c := newClient(t, server.URL)
	c.setup()
	c.want(200, "POST", "/private/pin", map[string]string{"pin": "2468"})
	c.want(200, "PUT", "/private/tags/secret", nil)
	var token struct{ Token string }
	c.call("POST", "/me/tokens", map[string]string{"name": "app"}, &token)

	file := zipOf(t,
		"Keep/a.json", `{"isTrashed":false,"title":"Open one","textContent":"words","labels":[{"name":"A&B"}],"createdTimestampUsec":1700000000000000,
			"attachments":[{"filePath":"a.png"},{"filePath":"b.png"}]}`,
		"Keep/a.png", pngHead+"1", "Keep/b.png", pngHead+"2",
		"Keep/c.json", `{"isTrashed":false,"title":"Open one","textContent":"same title","createdTimestampUsec":1700000000000001}`,
		"Keep/d.json", `{"isTrashed":false,"title":"Hush","textContent":"hidden words","labels":[{"name":"Secret"}],"createdTimestampUsec":1700000000000002}`,
		"Keep/e.json", `{"isTrashed":false,"title":"Gone soon","textContent":"binned","createdTimestampUsec":1700000000000003}`,
		"Keep/My hidden plan.json", `{"isTrashed":false,"title":"My hidden plan","labels":[{"name":"Secret"}],"createdTimestampUsec":"x"}`)
	s := c.upload(file, "")
	if counts(s) != [4]int{4, 0, 0, 1} || s.Problems[0].Name != "Note 5" {
		t.Fatalf("%+v", s)
	}
	c.want(202, "POST", "/import", []byte("url,title,tags\nnot-an-address,Secret link,secret\n"))
	s = c.imported()
	if len(s.Problems) != 1 || s.Problems[0].Name != "Line 2" || strings.Contains(s.Problems[0].Reason+s.Problems[0].Name, "Secret link") {
		t.Fatalf("locked: %+v", s.Problems)
	}
	c.call("POST", "/items", map[string]string{"url": w.address + "/post"}, &struct{}{})

	var open listing
	c.call("GET", "/items", nil, &open)
	for _, v := range open.Items {
		c.settled(v.ID)
		switch v.Title {
		case "Gone soon":
			c.want(200, "DELETE", "/items/"+v.ID, nil)
		case "Open one":
			if full := c.item(v.ID); len(full.Media) == 2 {
				c.want(200, "DELETE", "/items/"+v.ID+"/media/"+full.Media[1].ID, nil)
			}
		}
	}

	locked := export(c, "")
	all := names(locked)
	for _, v := range locked {
		all += v
	}
	for _, unwanted := range []string{"Hush", "hidden words", "Gone soon", "binned", "b.png", "state.json", "thumbs"} {
		if strings.Contains(all, unwanted) {
			t.Error("locked export holds", unwanted)
		}
	}
	note := locked["2023-11-14 Open one/item.md"] + locked["2023-11-14 Open one (2)/item.md"]
	if !strings.Contains(note, "  - \"media/m1-a.png\"") || !strings.Contains(note, "same title") || !strings.Contains(note, "\"a&b\"") ||
		locked["2023-11-14 Open one/media/m1-a.png"]+locked["2023-11-14 Open one (2)/media/m1-a.png"] != pngHead+"1" {
		t.Errorf("%s\n%q", names(locked), note)
	}
	if b := locked["bookmarks.html"]; !strings.Contains(b, `<A HREF="`+w.address+`/post" ADD_DATE="`) || !strings.Contains(b, "site.example") ||
		!strings.HasPrefix(b, "<!DOCTYPE NETSCAPE-Bookmark-file-1>") {
		t.Error(b)
	}

	c.want(200, "POST", "/private/unlock", map[string]string{"pin": "2468"})
	if s = c.imported(); s.Problems[0].Name == "Line 2" {
		t.Errorf("unlocked: %+v", s.Problems)
	}
	if !strings.Contains(names(export(c, "")), "Hush/item.md") {
		t.Error("unlocked export without the private item")
	}
	if strings.Contains(names(export(c, token.Token)), "Hush") {
		t.Error("an app key got a private item")
	}
}

func TestImportOverTheStorageLimit(t *testing.T) {
	w := newWorld(t)
	a, server := w.open()
	defer a.Close()
	defer server.Close()
	c := newClient(t, server.URL)
	c.setup()
	users, err := a.accounts.Users()
	check(t, err)
	limit := func(bytes int64) {
		_, err := a.db.Exec("UPDATE users SET storageLimit = ? WHERE id = ?", bytes, users[0].ID)
		check(t, err)
	}
	file := zipOf(t,
		"Keep/big.json", `{"isTrashed":false,"title":"Big","createdTimestampUsec":1,"attachments":[{"filePath":"big.png"}]}`,
		"Keep/big.png", pngHead+strings.Repeat("\x00", 1<<20),
		"Keep/small.json", `{"isTrashed":false,"title":"Small","textContent":"fits","createdTimestampUsec":2}`)

	limit(100)
	var answer struct{ Error struct{ Code string } }
	if status := c.call("POST", "/import", file, &answer); status != 413 || answer.Error.Code != "storage_full" {
		t.Fatal("upload:", status, answer)
	}
	limit(100 << 10) // the zip fits, the picture in it does not
	s := c.upload(file, "")
	if counts(s) != [4]int{1, 0, 0, 1} || s.Problems[0].Name != "Big" || s.Problems[0].Reason != "Your storage is full." {
		t.Fatalf("%+v", s)
	}
	limit(0)
	if s = c.upload(file, ""); counts(s) != [4]int{1, 1, 0, 0} {
		t.Fatalf("after making room: %+v", s)
	}
}

func TestCloseStopsAnImport(t *testing.T) {
	w := newWorld(t)
	a, server := w.open()
	c := newClient(t, server.URL)
	c.setup()
	files := []string{}
	for i := range 2000 {
		n := strconv.Itoa(i)
		files = append(files, "Keep/"+n+".json", `{"isTrashed":false,"title":"Note `+n+`","createdTimestampUsec":1}`)
	}
	c.want(202, "POST", "/import", zipOf(t, files...))
	c.want(409, "POST", "/import", []byte("url,title\n"))
	server.Close()
	began := time.Now()
	a.Close()
	if time.Since(began) > 10*time.Second {
		t.Error("slow to close")
	}
	left, _ := filepath.Glob(filepath.Join(w.data, "*", "tmp", "*"))
	items, _ := filepath.Glob(filepath.Join(w.data, "*", "items", "*", "*", "*"))
	if len(left) != 0 || len(items) >= 2000 {
		t.Error("left behind:", left, len(items))
	}
}
