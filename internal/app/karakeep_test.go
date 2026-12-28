package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"keepit/internal/store"
)

const karakeepSample = `
CREATE TABLE bookmarks(id TEXT, type TEXT, createdAt INTEGER, title TEXT, note TEXT);
CREATE TABLE bookmarkLinks(id TEXT, url TEXT, title TEXT, description TEXT, htmlContent TEXT);
CREATE TABLE bookmarkTexts(id TEXT, text TEXT);
CREATE TABLE bookmarkTags(id TEXT, name TEXT);
CREATE TABLE tagsOnBookmarks(bookmarkId TEXT, tagId TEXT);
CREATE TABLE assets(id TEXT, assetType TEXT, bookmarkId TEXT, userId TEXT, fileName TEXT);
INSERT INTO bookmarks VALUES('b1','link',1795310695,NULL,'My remark'),('b2','text',1795361047,NULL,NULL),('b3','link',1795361050,NULL,NULL);
INSERT INTO bookmarkLinks VALUES('b1','https://site.example/a','A page','Short words','<p>x</p>'),('b3','https://site.example/a?utm_source=share','A page','Short words',NULL);
INSERT INTO bookmarkTexts VALUES('b2','A plain note');
INSERT INTO bookmarkTags VALUES('t1','Home Lab'),('t2','Second');
INSERT INTO tagsOnBookmarks VALUES('b1','t1'),('b3','t2');
INSERT INTO assets VALUES('f1','linkFullPageArchive','b1','u1',NULL),('f2','linkScreenshot','b1','u1',NULL),('f3','linkFullPageArchive','b3','u1',NULL);`

func TestImportKarakeep(t *testing.T) {
	w := newWorld(t)
	w.put("manifest.json", `{"name":"page","hosts":["*"],"returns":["text"],"command":["sh","{dir}/run.sh"],"html":true}`)
	a, server := w.open()
	defer a.Close()
	defer server.Close()
	c := newClient(t, server.URL)
	c.setup()
	folder := t.TempDir()
	database := filepath.Join(folder, "db.db")
	db, err := store.OpenSQLite(database)
	check(t, err)
	_, err = db.Exec(karakeepSample)
	check(t, err)
	db.Close()
	for id, content := range map[string]string{"f1": "<!doctype html><html><body>copy</body></html>", "f3": "<!doctype html><html><body>second copy</body></html>", "f2": "\x89PNG\r\n\x1a\nnot really"} {
		check(t, os.MkdirAll(filepath.Join(folder, "u1", id), 0o700))
		check(t, os.WriteFile(filepath.Join(folder, "u1", id, "asset.bin"), []byte(content), 0o600))
	}
	done, err := a.ImportKarakeep(context.Background(), database, folder, "owner")
	if err != nil || done != (Imported{Items: 2, Files: 3, Skipped: 1}) {
		t.Fatal(done, err)
	}
	var list struct{ Items []store.View }
	c.call("GET", "/items", nil, &list)
	if len(list.Items) != 2 || list.Items[0].Text != "A plain note" || list.Items[0].Created.Unix() != 1795361047 {
		t.Fatalf("%+v", list.Items)
	}
	link := c.item(list.Items[1].ID)
	if link.Title != "A page" || link.Text != "My remark\n\n---\n\nFetched text" || !slices.Contains(link.Tags, "home-lab") || !link.Complete ||
		!slices.Contains(link.Tags, "second") || len(link.Media) != 3 || link.Media[0].Name != "screenshot.png" || link.Media[1].Type != "file" {
		t.Fatalf("%+v", link)
	}
	if done, err = a.ImportKarakeep(context.Background(), database, folder, "owner"); err != nil || done != (Imported{Skipped: 3}) {
		t.Fatal("second time:", done, err)
	}
}
