// Package uploads receives large files in pieces that can be resumed. Partial
// files live on the data drive; the size of the file is the resume position.
package uploads

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"keepit/internal/media"
	"keepit/internal/store"
)

// ChunkSize is the largest piece a client should send.
const ChunkSize = 8 << 20

// An unfinished upload is dropped after this long.
const maxAge = 7 * 24 * time.Hour

var (
	ErrNotFound = errors.New("This upload does not exist.")
	ErrFull     = errors.New("Your storage is full.")
	ErrTooLong  = errors.New("More data arrived than announced.")
	ErrBadSize  = errors.New("The file size is missing or too large.")
)

// OffsetError tells the client where to continue.
type OffsetError struct{ Offset int64 }

func (e OffsetError) Error() string { return "Continue from the position given." }

const schema = `CREATE TABLE IF NOT EXISTS uploads(id TEXT PRIMARY KEY, user TEXT NOT NULL, item TEXT NOT NULL,
 name TEXT NOT NULL, size INTEGER NOT NULL, created INTEGER NOT NULL);`

type Upload struct {
	ID, User, Item, Name string
	Size                 int64
}

type Uploads struct {
	db    *sql.DB
	store *store.Store
	// Limit is a user's storage limit in bytes, 0 for none.
	Limit func(user string) (int64, error)
	mu    sync.Mutex
	busy  map[string]*sync.Mutex
}

func New(db *sql.DB, s *store.Store, limit func(string) (int64, error)) (*Uploads, error) {
	_, err := db.Exec(schema)
	return &Uploads{db: db, store: s, Limit: limit, busy: map[string]*sync.Mutex{}}, err
}

// Room is how many more bytes a user may store: everything on disk, removed
// files and Trash included, plus uploads still under way.
func (u *Uploads) Room(user string) (int64, error) {
	limit, err := u.Limit(user)
	if err != nil || limit == 0 {
		return 1 << 62, err
	}
	used, err := u.store.Used(user)
	if err != nil {
		return 0, err
	}
	var reserved int64
	err = u.db.QueryRow("SELECT coalesce(sum(size), 0) FROM uploads WHERE user = ?", user).Scan(&reserved)
	return limit - used - reserved, err
}

func (u *Uploads) path(user, id string) string {
	return filepath.Join(u.store.UserDir(user), "uploads", id+".part")
}

func (u *Uploads) Create(user, item, name string, size int64) (Upload, error) {
	up := Upload{ID: store.NewID(), User: user, Item: item, Name: store.SafeName(name), Size: size}
	if size <= 0 || size > 1<<40 {
		return up, ErrBadSize
	}
	if _, err := u.store.Get(user, item); err != nil {
		return up, err
	}
	u.mu.Lock() // two uploads must not both take the last free space
	defer u.mu.Unlock()
	room, err := u.Room(user)
	if err != nil {
		return up, err
	}
	if size > room {
		return up, ErrFull
	}
	if err := os.MkdirAll(filepath.Dir(u.path(user, up.ID)), 0o700); err != nil {
		return up, err
	}
	if err := os.WriteFile(u.path(user, up.ID), nil, 0o600); err != nil {
		return up, err
	}
	_, err = u.db.Exec("INSERT INTO uploads VALUES(?,?,?,?,?,?)", up.ID, user, item, up.Name, size, time.Now().Unix())
	return up, err
}

// Get returns a user's upload and how many bytes have arrived.
func (u *Uploads) Get(user, id string) (Upload, int64, error) {
	up := Upload{ID: id, User: user}
	err := u.db.QueryRow("SELECT item, name, size FROM uploads WHERE id = ? AND user = ?", id, user).Scan(&up.Item, &up.Name, &up.Size)
	if errors.Is(err, sql.ErrNoRows) {
		return up, 0, ErrNotFound
	}
	if err != nil {
		return up, 0, err
	}
	info, err := os.Stat(u.path(user, id))
	if errors.Is(err, fs.ErrNotExist) {
		if checkErr := u.store.Check(); checkErr != nil {
			return up, 0, checkErr
		}
		return up, 0, ErrNotFound
	}
	if err != nil {
		return up, 0, err
	}
	return up, info.Size(), nil
}

func (u *Uploads) lock(id string) func() {
	u.mu.Lock()
	m := u.busy[id]
	if m == nil {
		m = &sync.Mutex{}
		u.busy[id] = m
	}
	u.mu.Unlock()
	m.Lock()
	return m.Unlock
}

// Write adds one piece at offset. When the last byte has arrived the file is
// attached to the item, which is returned.
func (u *Uploads) Write(ctx context.Context, user, id string, offset int64, body io.Reader) (int64, *store.Item, error) {
	if _, _, err := u.Get(user, id); err != nil {
		return 0, nil, err
	}
	defer u.lock(id)()
	up, have, err := u.Get(user, id)
	if err != nil {
		return 0, nil, err
	}
	if offset != have {
		return have, nil, OffsetError{have}
	}
	file, err := os.OpenFile(u.path(user, id), os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return have, nil, err
	}
	written, copyErr := io.Copy(file, io.LimitReader(body, up.Size-have+1))
	syncErr := file.Sync()
	closeErr := file.Close()
	have += written
	if have > up.Size {
		return offset, nil, errors.Join(ErrTooLong, os.Truncate(u.path(user, id), offset))
	}
	if err := errors.Join(copyErr, syncErr, closeErr); err != nil {
		return have, nil, err // what arrived stays; the client resumes from there
	}
	if have < up.Size {
		return have, nil, nil
	}
	item, err := u.attach(context.WithoutCancel(ctx), up)
	return have, item, err
}

func (u *Uploads) attach(ctx context.Context, up Upload) (*store.Item, error) {
	work, err := u.store.TempDir(up.User)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	path := filepath.Join(work, "upload")
	if err := os.Rename(u.path(up.User, up.ID), path); err != nil {
		return nil, err
	}
	prepared, err := media.Prepare(ctx, path, up.Name, "upload:"+up.ID)
	var item *store.Item
	if err == nil {
		item, err = u.store.Update(up.User, up.Item, prepared.MoveInto)
	}
	if _, deleteErr := u.db.Exec("DELETE FROM uploads WHERE id = ?", up.ID); err == nil {
		err = deleteErr
	}
	u.mu.Lock()
	delete(u.busy, up.ID)
	u.mu.Unlock()
	return item, err
}

// Clean drops uploads that were given up and working folders left by a crash.
func (u *Uploads) Clean(users []string, everything bool) error {
	old := time.Now().Add(-maxAge).Unix()
	rows, err := u.db.Query("SELECT user, id FROM uploads WHERE created < ?", old)
	if err != nil {
		return err
	}
	var stale [][2]string
	for rows.Next() {
		var user, id string
		if err := rows.Scan(&user, &id); err != nil {
			rows.Close()
			return err
		}
		stale = append(stale, [2]string{user, id})
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, s := range stale {
		if err := os.Remove(u.path(s[0], s[1])); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if _, err := u.db.Exec("DELETE FROM uploads WHERE id = ?", s[1]); err != nil {
			return err
		}
	}
	if !everything { // working folders are in use while the program runs
		return nil
	}
	for _, user := range users {
		if err := os.RemoveAll(filepath.Join(u.store.UserDir(user), "tmp")); err != nil {
			return err
		}
	}
	return nil
}
