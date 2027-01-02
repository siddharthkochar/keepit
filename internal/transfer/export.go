package transfer

import (
	"archive/zip"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"

	"keepit/internal/store"
)

// Export writes the user's items as a zip while reading them, one folder per
// item and a bookmarks file for the links. Trash is left out, and hidden items
// unless hidden is true. refs lists the items to look at.
func Export(w io.Writer, s *store.Store, refs []store.Ref, hidden bool) error {
	archive := zip.NewWriter(w)
	folders := map[string]bool{}
	var links strings.Builder
	slices.SortFunc(refs, func(a, b store.Ref) int { return strings.Compare(a.ID, b.ID) })
	for _, ref := range refs {
		it, err := s.Get(ref.User, ref.ID)
		if errors.Is(err, store.ErrNotFound) {
			continue // deleted meanwhile
		}
		if err != nil {
			return err
		}
		if it.State.TrashedAt != nil || (!hidden && s.IsHidden(it.User, it.State.Private, it.Tags)) {
			continue
		}
		folder := folderName(it, folders)
		if err := exportItem(archive, s, it, folder); err != nil {
			return err
		}
		if _, err := store.ParseURL(it.URL); err == nil {
			added := it.Created.Unix()
			fmt.Fprintf(&links, "    <DT><A HREF=\"%s\" ADD_DATE=\"%d\" TAGS=\"%s\">%s</A>\n", html.EscapeString(it.URL), added,
				html.EscapeString(strings.Join(it.Tags, ",")), html.EscapeString(cmp.Or(it.Title, it.URL)))
		}
	}
	bookmarks := "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<META HTTP-EQUIV=\"Content-Type\" CONTENT=\"text/html; charset=UTF-8\">\n" +
		"<TITLE>Bookmarks</TITLE>\n<H1>Bookmarks</H1>\n<DL><p>\n" + links.String() + "</DL><p>\n"
	if err := exportText(archive, "bookmarks.html", bookmarks, time.Now()); err != nil {
		return err
	}
	return archive.Close()
}

// folderName is readable, and different for two items with the same title.
func folderName(it *store.Item, taken map[string]bool) string {
	line, _, _ := strings.Cut(strings.TrimSpace(it.Text), "\n")
	base := store.SafeName(it.Created.UTC().Format("2006-01-02") + " " + cmp.Or(it.Title, line, it.Site, "note"))
	name := base
	for i := 2; taken[strings.ToLower(name)]; i++ {
		name = fmt.Sprintf("%s (%d)", base, i)
	}
	taken[strings.ToLower(name)] = true
	return name
}

func exportText(archive *zip.Writer, name, content string, changed time.Time) error {
	entry, err := archive.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: changed})
	if err != nil {
		return err
	}
	_, err = io.WriteString(entry, content)
	return err
}

// exportItem adds the files of an item and then item.md, which names the ones
// that are there.
func exportItem(archive *zip.Writer, s *store.Store, it *store.Item, folder string) error {
	var present, missing []string
	for _, m := range it.Media {
		name := "media/" + strings.ReplaceAll(m.File, `\`, "_")
		file, err := os.Open(store.MediaPath(it, m))
		if errors.Is(err, fs.ErrNotExist) {
			if err := s.Check(); err != nil {
				return err
			}
			missing = append(missing, name)
			continue
		}
		if err != nil {
			return err
		}
		// pictures and videos do not get smaller, and packing them is slow
		entry, err := archive.CreateHeader(&zip.FileHeader{Name: folder + "/" + name, Method: zip.Store, Modified: it.Updated})
		if err == nil {
			_, err = io.Copy(entry, file)
		}
		file.Close()
		if err != nil {
			return err
		}
		present = append(present, name)
	}
	return exportText(archive, folder+"/item.md", itemFile(it, present, missing), it.Updated)
}

// itemFile is item.md with the paths as they are in the export.
func itemFile(it *store.Item, present, missing []string) string {
	var b strings.Builder
	encoder := json.NewEncoder(&b)
	encoder.SetEscapeHTML(false)
	line := func(key string, value any) {
		b.WriteString(key)
		encoder.Encode(value) // ends the line
	}
	b.WriteString("---\n")
	line("title: ", it.Title)
	line("url: ", it.URL)
	line("created: ", it.Created.UTC().Format(time.RFC3339))
	line("updated: ", it.Updated.UTC().Format(time.RFC3339))
	line("tags: ", it.Tags)
	for _, list := range []struct {
		key   string
		names []string
	}{{"media", present}, {"missing", missing}} {
		if len(list.names) == 0 {
			continue
		}
		b.WriteString(list.key + ":\n")
		for _, name := range list.names {
			line("  - ", name)
		}
	}
	b.WriteString("---\n")
	if it.Text != "" {
		b.WriteString(it.Text + "\n")
	}
	return b.String()
}
