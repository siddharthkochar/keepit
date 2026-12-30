package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

// OpenSQLite opens a database with one connection, which keeps memory low and
// avoids "database is busy" errors.
func OpenSQLite(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", "file:"+strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23").Replace(path)+
		"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, db.Ping()
}

const indexSchema = `
CREATE TABLE IF NOT EXISTS items(
 id TEXT PRIMARY KEY, user TEXT NOT NULL, path TEXT NOT NULL, urlkey TEXT NOT NULL, kind TEXT NOT NULL,
 trashed INTEGER NOT NULL, created INTEGER NOT NULL, bytes INTEGER NOT NULL, purgeAt INTEGER NOT NULL, doc TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS items_list ON items(user, trashed, created DESC, id DESC);
CREATE INDEX IF NOT EXISTS items_url ON items(user, urlkey);
CREATE TABLE IF NOT EXISTS item_tags(id TEXT NOT NULL, user TEXT NOT NULL, tag TEXT NOT NULL, PRIMARY KEY(id, tag));
CREATE INDEX IF NOT EXISTS item_tags_user ON item_tags(user, tag);
CREATE TABLE IF NOT EXISTS item_private(id TEXT PRIMARY KEY);
CREATE TABLE IF NOT EXISTS item_tagstate(id TEXT NOT NULL, user TEXT NOT NULL, tag TEXT NOT NULL, state TEXT NOT NULL, PRIMARY KEY(id, tag));
-- also fires for an older program that rewrites an item's tags and does not know this table
CREATE TRIGGER IF NOT EXISTS item_tagstate_end AFTER DELETE ON item_tags
BEGIN DELETE FROM item_tagstate WHERE id = OLD.id AND tag = OLD.tag; END;`

func openIndex(path string) (*sql.DB, bool, error) {
	_, statErr := os.Stat(path)
	db, err := OpenSQLite(path)
	if err != nil {
		return nil, false, err
	}
	_, err = db.Exec(indexSchema)
	return db, errors.Is(statErr, fs.ErrNotExist), err
}

func (s *Store) index(it *Item) error {
	path, err := filepath.Rel(s.data, it.dir)
	if err != nil {
		return err
	}
	urlKey, trashed, purgeAt := "", int64(0), int64(0)
	if u, err := ParseURL(it.URL); err == nil {
		urlKey = URLKey(u)
	}
	if it.State.TrashedAt != nil {
		trashed = it.State.TrashedAt.UnixMilli()
	}
	for _, r := range it.State.Removed {
		if at := r.At.UnixMilli(); !r.Purged && (purgeAt == 0 || at < purgeAt) {
			purgeAt = at
		}
	}
	doc, err := json.Marshal(it.View().Short())
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.Exec("INSERT OR REPLACE INTO items VALUES(?,?,?,?,?,?,?,?,?,?)", it.ID, it.User, filepath.ToSlash(path), urlKey,
		it.Kind(), trashed, it.Created.UnixMilli(), it.Bytes(), purgeAt, string(doc))
	if err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM item_tagstate WHERE id = ?", it.ID); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM item_tags WHERE id = ?", it.ID); err != nil {
		return err
	}
	for _, tag := range it.Tags {
		if _, err := tx.Exec("INSERT OR IGNORE INTO item_tags VALUES(?,?,?)", it.ID, it.User, tag); err != nil {
			return err
		}
	}
	// "no" is written first, so that it wins
	for _, said := range []struct {
		state string
		tags  []string
	}{{"no", it.State.NotShared}, {"own", it.State.OwnTags}} {
		for _, tag := range said.tags {
			if _, err := tx.Exec("INSERT OR IGNORE INTO item_tagstate VALUES(?,?,?,?)", it.ID, it.User, tag, said.state); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec("DELETE FROM item_private WHERE id = ?", it.ID); err != nil {
		return err
	}
	if it.State.Private {
		if _, err := tx.Exec("INSERT INTO item_private VALUES(?)", it.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) unindex(id string) error {
	if _, err := s.db.Exec("DELETE FROM item_tagstate WHERE id = ?", id); err != nil {
		return err
	}
	if _, err := s.db.Exec("DELETE FROM item_tags WHERE id = ?", id); err != nil {
		return err
	}
	if _, err := s.db.Exec("DELETE FROM item_private WHERE id = ?", id); err != nil {
		return err
	}
	_, err := s.db.Exec("DELETE FROM items WHERE id = ?", id)
	return err
}

// Ref names one item of one user.
type Ref struct{ User, ID string }

func (s *Store) ids(query string, args ...any) ([]Ref, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Ref
	for rows.Next() {
		var r Ref
		if err := rows.Scan(&r.User, &r.ID); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

type Filter struct {
	Kind  string
	Tag   string
	Trash bool
	Show  Show
}

func (s *Store) where(user string, f Filter) (string, []any) {
	where, args := "user = ?", []any{user}
	if f.Trash {
		where += " AND trashed > 0"
	} else {
		where += " AND trashed = 0"
	}
	if f.Kind != "" {
		where, args = where+" AND kind = ?", append(args, f.Kind)
	}
	if f.Tag != "" {
		where, args = where+" AND id IN (SELECT id FROM item_tags WHERE user = ? AND tag = ?)", append(args, user, f.Tag)
	}
	if f.Show != Everything {
		rule, more := s.hiddenRule(user)
		if f.Show == NotHidden {
			rule = "NOT " + rule
		}
		where, args = where+" AND "+rule, append(args, more...)
	}
	return where, args
}

func scanDocs(rows *sql.Rows, err error) ([]View, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []View{}
	for rows.Next() {
		var doc string
		var v View
		if err := rows.Scan(&doc); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(doc), &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// List returns one page, newest first, and the number of matching items.
func (s *Store) List(user string, f Filter, offset, limit int) ([]View, int, error) {
	where, args := s.where(user, f)
	var total int
	if err := s.db.QueryRow("SELECT count(*) FROM items WHERE "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	views, err := scanDocs(s.db.Query("SELECT doc FROM items WHERE "+where+" ORDER BY created DESC, id DESC LIMIT ? OFFSET ?",
		append(args, limit, offset)...))
	return views, total, err
}

// Pick filters an ordered list of search results and returns one page of it.
func (s *Store) Pick(user string, f Filter, ordered []string, offset, limit int) ([]View, int, error) {
	where, args := s.where(user, f)
	refs, err := s.ids("SELECT user, id FROM items WHERE "+where, args...)
	if err != nil {
		return nil, 0, err
	}
	allowed := make(map[string]bool, len(refs))
	for _, r := range refs {
		allowed[r.ID] = true
	}
	matching := make([]string, 0, len(ordered))
	for _, id := range ordered {
		if allowed[id] {
			matching = append(matching, id)
		}
	}
	page := []View{}
	for i := offset; i < len(matching) && len(page) < limit; i++ {
		found, err := scanDocs(s.db.Query("SELECT doc FROM items WHERE id = ?", matching[i]))
		if err != nil {
			return nil, 0, err
		}
		page = append(page, found...)
	}
	return page, len(matching), nil
}

type TagCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// Tags counts the tags of the items that may be shown.
func (s *Store) Tags(user string, show Show) ([]TagCount, error) {
	where, args := s.where(user, Filter{Show: show})
	rows, err := s.db.Query("SELECT tag, count(*) FROM item_tags WHERE id IN (SELECT id FROM items WHERE "+where+
		") GROUP BY tag ORDER BY count(*) DESC, tag", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TagCount{}
	for rows.Next() {
		var t TagCount
		if err := rows.Scan(&t.Name, &t.Count); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// FindURL returns the id of the user's item (not in Trash) for this address.
func (s *Store) FindURL(user, urlKey string) (string, error) {
	var id string
	err := s.db.QueryRow("SELECT id FROM items WHERE user = ? AND urlkey = ? AND trashed = 0 ORDER BY created LIMIT 1", user, urlKey).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// Used is the disk space of a user's media.
func (s *Store) Used(user string) (int64, error) {
	var total int64
	err := s.db.QueryRow("SELECT coalesce(sum(bytes), 0) FROM items WHERE user = ?", user).Scan(&total)
	return total, err
}

// All lists every item of every user, or of one user.
func (s *Store) All(user string) ([]Ref, error) {
	return s.ids("SELECT user, id FROM items WHERE ? = '' OR user = ?", user, user)
}
