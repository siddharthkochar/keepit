package app

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"keepit/internal/accounts"
	"keepit/internal/markdown"
	"keepit/internal/media"
	"keepit/internal/plugins"
	"keepit/internal/store"
	"keepit/internal/tags"
)

// Imported counts what an import did.
type Imported struct{ Items, Files, Skipped int }

type karakeepItem struct {
	id, kind, title, note, url, description, html, text string
	created                                             int64
	tags                                                []string
	files                                               []karakeepFile
}

type karakeepFile struct{ id, user, kind, name string }

// The order in which files appear in the item, with a name for those without one.
var karakeepFiles = []struct{ kind, name string }{
	{"linkVideo", "video"}, {"linkBannerImage", "picture"}, {"bookmarkAsset", "file"}, {"userUploaded", "file"},
	{"linkScreenshot", "screenshot"}, {"linkPdf", "page"}, {"linkFullPageArchive", "page-copy"}, {"linkPrecrawledArchive", "page-copy"},
}

func karakeepOrder(kind string) int {
	return slices.IndexFunc(karakeepFiles, func(f struct{ kind, name string }) bool { return f.kind == kind })
}

// ImportKarakeep copies every bookmark of a Karakeep database into a user's
// items. database is a copy of Karakeep's db.db and assets its assets folder;
// both are only read. An address that is there already only gets the files and
// tags it lacks, so the import can be run again.
func (a *App) ImportKarakeep(ctx context.Context, database, assets, userName string) (Imported, error) {
	var done Imported
	all, err := a.accounts.Users()
	if err != nil {
		return done, err
	}
	i := slices.IndexFunc(all, func(u accounts.User) bool { return strings.EqualFold(u.Name, userName) })
	if i < 0 {
		return done, fmt.Errorf("there is no user %q", userName)
	}
	user := all[i].ID
	list, err := readKarakeep(database)
	if err != nil {
		return done, err
	}
	notes, err := a.noteTimes(user)
	if err != nil {
		return done, err
	}
	for _, from := range list {
		known, id, err := a.known(user, from, notes)
		if err != nil {
			return done, err
		}
		if known {
			files, err := a.addMissing(ctx, user, id, assets, from)
			if err != nil {
				return done, fmt.Errorf("bookmark %s: %w", from.id, err)
			}
			done.Files += files
			done.Skipped++
			continue
		}
		files, err := a.importOne(ctx, user, assets, from)
		if err != nil {
			return done, fmt.Errorf("bookmark %s: %w", from.id, err)
		}
		done.Items++
		done.Files += files
	}
	return done, nil
}

type noteKey struct {
	created int64
	text    string
}

func (a *App) noteTimes(user string) (map[noteKey]bool, error) {
	refs, err := a.Store.All(user)
	if err != nil {
		return nil, err
	}
	notes := map[noteKey]bool{}
	for _, ref := range refs {
		it, err := a.Store.Get(user, ref.ID)
		if err != nil {
			return nil, err
		}
		if it.URL == "" {
			notes[noteKey{it.Created.Unix(), strings.TrimSpace(it.Text)}] = true
		}
	}
	return notes, nil
}

func (a *App) known(user string, from karakeepItem, notes map[noteKey]bool) (bool, string, error) {
	if from.url == "" {
		return notes[noteKey{from.created, strings.TrimSpace(from.body())}], "", nil
	}
	u, err := store.ParseURL(from.url)
	if err != nil {
		return false, "", err
	}
	id, err := a.Store.FindURL(user, store.URLKey(u))
	return id != "", id, err
}

// body is the text of a bookmark, with the user's own note first.
func (k karakeepItem) body() string {
	parts := slices.DeleteFunc([]string{strings.TrimSpace(k.note), strings.TrimSpace(k.text)}, func(s string) bool { return s == "" })
	return strings.Join(parts, "\n\n---\n\n")
}

func (a *App) importOne(ctx context.Context, user, assets string, from karakeepItem) (int, error) {
	work, err := a.Store.TempDir(user)
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(work)
	it := &store.Item{User: user, URL: from.url, Title: from.title, Tags: from.tags, Created: time.Unix(from.created, 0).UTC()}
	if from.url != "" {
		u, err := store.ParseURL(from.url)
		if err != nil {
			return 0, err
		}
		it.URL, it.Site = u.String(), store.Site(u)
		if from.text, err = a.pageText(ctx, assets, work, from); err != nil {
			return 0, err
		}
	}
	it.Text = from.body()
	if from.note != "" {
		it.State.Edited = map[string]bool{"text": true}
	}
	ready, err := prepareFiles(ctx, assets, work, from.files)
	if err != nil {
		return 0, err
	}
	found := map[string]bool{}
	for _, p := range ready {
		found[p.Type] = true
	}
	state := func(have bool) string {
		if have {
			return store.Done
		}
		return store.None
	}
	if from.url != "" {
		it.SetPart("text", state(it.Text != ""), "")
		it.SetPart("images", state(found["image"]), "")
		it.SetPart("video", state(found["video"]), "")
	}
	it.SetPart("tags", store.Done, "")
	if err := a.Store.Create(it); err != nil {
		return 0, err
	}
	_, err = a.Store.Update(user, it.ID, func(it *store.Item) error {
		for _, p := range ready {
			if err := p.MoveInto(it); err != nil {
				return err
			}
		}
		it.SetRuleTags(tags.Rules(it))
		return nil
	})
	return len(ready), err
}

// prepareFiles copies the attached files into work and examines them.
func prepareFiles(ctx context.Context, assets, work string, files []karakeepFile) ([]media.Prepared, error) {
	var ready []media.Prepared
	for i, f := range files {
		order := karakeepOrder(f.kind)
		if order < 0 {
			continue // the text of the page, which pageText uses
		}
		target := filepath.Join(work, fmt.Sprintf("file-%d", i))
		if err := copyFile(filepath.Join(assets, f.user, f.id, "asset.bin"), target); err != nil {
			return nil, err
		}
		p, err := media.Prepare(ctx, target, cmp.Or(f.name, karakeepFiles[order].name), "karakeep:"+f.id)
		if err != nil {
			return nil, err
		}
		ready = append(ready, p)
	}
	return ready, nil
}

// addMissing completes an item that exists: Karakeep can hold one page under two addresses.
func (a *App) addMissing(ctx context.Context, user, id, assets string, from karakeepItem) (int, error) {
	if id == "" {
		return 0, nil
	}
	it, err := a.Store.Get(user, id)
	if err != nil {
		return 0, err
	}
	files := slices.DeleteFunc(slices.Clone(from.files), func(f karakeepFile) bool { return it.Has("karakeep:"+f.id, "") })
	work, err := a.Store.TempDir(user)
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(work)
	ready, err := prepareFiles(ctx, assets, work, files)
	if err != nil {
		return 0, err
	}
	added := 0
	_, err = a.Store.Update(user, id, func(it *store.Item) error {
		it.AddTags(from.tags)
		for _, p := range ready {
			if it.Has(p.Key, p.Hash) {
				continue
			}
			if err := p.MoveInto(it); err != nil {
				return err
			}
			added++
		}
		return nil
	})
	return added, err
}

// pageText turns the page that Karakeep kept into text, using the "page" plugin.
func (a *App) pageText(ctx context.Context, assets, work string, from karakeepItem) (string, error) {
	page := filepath.Join(work, "page.html")
	i := slices.IndexFunc(from.files, func(f karakeepFile) bool { return f.kind == "linkHtmlContent" })
	switch {
	case i >= 0:
		if err := copyFile(filepath.Join(assets, from.files[i].user, from.files[i].id, "asset.bin"), page); err != nil {
			return "", err
		}
	case from.html != "":
		if err := os.WriteFile(page, []byte(from.html), 0o600); err != nil {
			return "", err
		}
	default:
		return from.description, nil
	}
	p := slices.IndexFunc(a.plugins, func(m plugins.Manifest) bool { return m.Name == "page" })
	if p < 0 {
		return from.description, nil
	}
	request := plugins.Request{URL: from.url, Want: "text", HTMLFile: page, OutDir: work, FromBrowser: true, Proxy: a.proxy.URL.String()}
	result, err := a.Jobs.Runner.Run(ctx, a.plugins[p], request, 1<<30, nil)
	if err != nil {
		return "", fmt.Errorf("reading the page: %w", err)
	}
	return cmp.Or(markdown.Clean(result.Text), from.description), nil
}

func copyFile(from, to string) error {
	source, err := os.Open(from)
	if err != nil {
		return err
	}
	defer source.Close()
	target, err := os.Create(to)
	if err != nil {
		return err
	}
	if _, err := io.Copy(target, source); err != nil {
		target.Close()
		return err
	}
	return target.Close()
}

func readKarakeep(path string) ([]karakeepItem, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	list := []karakeepItem{}
	at := map[string]int{}
	err = each(db, `SELECT b.id, b.type, b.createdAt, coalesce(b.title, l.title, ''), coalesce(b.note, ''), coalesce(l.url, ''),
		coalesce(l.description, ''), coalesce(l.htmlContent, ''), coalesce(t.text, '')
		FROM bookmarks b LEFT JOIN bookmarkLinks l ON l.id = b.id LEFT JOIN bookmarkTexts t ON t.id = b.id ORDER BY b.createdAt, b.id`,
		func(scan func(...any) error) error {
			var k karakeepItem
			err := scan(&k.id, &k.kind, &k.created, &k.title, &k.note, &k.url, &k.description, &k.html, &k.text)
			at[k.id] = len(list)
			list = append(list, k)
			return err
		})
	if err != nil {
		return nil, err
	}
	err = each(db, "SELECT x.bookmarkId, t.name FROM tagsOnBookmarks x JOIN bookmarkTags t ON t.id = x.tagId ORDER BY t.name",
		func(scan func(...any) error) error {
			var id, name string
			err := scan(&id, &name)
			if i, ok := at[id]; ok {
				list[i].tags = append(list[i].tags, name)
			}
			return err
		})
	if err != nil {
		return nil, err
	}
	err = each(db, "SELECT bookmarkId, id, userId, assetType, coalesce(fileName, '') FROM assets WHERE bookmarkId IS NOT NULL ORDER BY id",
		func(scan func(...any) error) error {
			var id string
			var f karakeepFile
			err := scan(&id, &f.id, &f.user, &f.kind, &f.name)
			if i, ok := at[id]; ok {
				list[i].files = append(list[i].files, f)
			}
			return err
		})
	for _, k := range list {
		slices.SortStableFunc(k.files, func(a, b karakeepFile) int { return karakeepOrder(a.kind) - karakeepOrder(b.kind) })
	}
	return list, err
}

func each(db *sql.DB, query string, row func(scan func(...any) error) error) error {
	rows, err := db.Query(query)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := row(rows.Scan); err != nil {
			return err
		}
	}
	return rows.Err()
}
