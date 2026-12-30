package store

import (
	"database/sql"
	"errors"
	"fmt"
	"hash/fnv"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

var (
	ErrNotFound = errors.New("That item does not exist.")
	ErrNoDrive  = errors.New("The data drive is not connected.")
	// ErrStale means the item changed since the caller read it.
	ErrStale = errors.New("This item changed in the meantime.")
)

const marker = ".keepit-data"

type Store struct {
	data  string
	db    *sql.DB
	locks [256]sync.Mutex
	// OnSave is called after an item was written; content is false when only job states changed.
	OnSave   func(it *Item, content bool)
	OnDelete func(user, id string)
	// PrivateTags lists the tags that hide their items.
	PrivateTags func(user string) []string
	// Grants lists what others share with this person.
	Grants func(person string) []Grant
}

// Open opens the data folder and its index. With fresh (a new installation) the
// data folder is created and marked; otherwise the marker must already be there,
// so that an unplugged drive is never mistaken for an empty library.
func Open(data, config string, fresh bool) (*Store, error) {
	s := &Store{data: data, OnSave: func(*Item, bool) {}, OnDelete: func(string, string) {},
		PrivateTags: func(string) []string { return nil }, Grants: func(string) []Grant { return nil }}
	if err := s.Check(); err != nil {
		if !fresh {
			return nil, fmt.Errorf("%w The file %s is missing in %s", err, marker, data)
		}
		if err := os.MkdirAll(data, 0o700); err != nil {
			return nil, err
		}
		if err := WriteAtomic(filepath.Join(data, marker), []byte("KeepIt data folder. Do not delete this file.\n")); err != nil {
			return nil, err
		}
	}
	db, rebuild, err := openIndex(filepath.Join(config, "index.db"))
	if err != nil {
		return nil, err
	}
	s.db = db
	if rebuild {
		if _, err := s.Rescan(""); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

// Check fails when the data drive is not there.
func (s *Store) Check() error {
	if _, err := os.Stat(filepath.Join(s.data, marker)); err != nil {
		return ErrNoDrive
	}
	return s.pingIndex()
}

func (s *Store) pingIndex() error {
	if s.db == nil {
		return nil
	}
	return s.db.Ping()
}

// UserDir is where a user's files live.
func (s *Store) UserDir(user string) string { return filepath.Join(s.data, user) }

// TempDir is on the data drive, so that moving a finished file into an item is a rename.
func (s *Store) TempDir(user string) (string, error) {
	if err := s.Check(); err != nil {
		return "", err
	}
	root := filepath.Join(s.UserDir(user), "tmp")
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	return os.MkdirTemp(root, "work-*")
}

func (s *Store) lock(id string) func() {
	h := fnv.New32a()
	h.Write([]byte(id))
	m := &s.locks[h.Sum32()%uint32(len(s.locks))]
	m.Lock()
	return m.Unlock
}

// Create saves a new item; ID, times and the folder are filled in. An import
// may set Created itself.
func (s *Store) Create(it *Item) error {
	if err := s.Check(); err != nil {
		return err
	}
	now := time.Now().UTC().Truncate(time.Second)
	it.ID = NewID()
	it.Updated = now
	if it.Created.IsZero() {
		it.Created = now
	}
	it.Title, it.Text, it.Tags = cleanTitle(it.Title), cleanText(it.Text), normalTags(it.Tags)
	it.State.Version = 1
	it.dir = filepath.Join(s.UserDir(it.User), "items", it.Created.UTC().Format("2006"), it.Created.UTC().Format("01"), it.ID)
	if err := os.MkdirAll(filepath.Join(it.dir, "media"), 0o700); err != nil {
		return err
	}
	defer s.lock(it.ID)()
	if err := save(it); err != nil {
		return err
	}
	if err := s.index(it); err != nil {
		return err
	}
	s.OnSave(it, true)
	return nil
}

func (s *Store) read(user, id string) (*Item, bool, error) {
	var path string
	err := s.db.QueryRow("SELECT path FROM items WHERE id = ? AND user = ?", id, user).Scan(&path)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, ErrNotFound
	}
	if err != nil {
		return nil, false, err
	}
	it, edited, err := load(filepath.Join(s.data, filepath.FromSlash(path)), user, id)
	if errors.Is(err, fs.ErrNotExist) {
		if checkErr := s.Check(); checkErr != nil {
			return nil, false, checkErr
		}
		return nil, false, ErrNotFound
	}
	return it, edited, err
}

// Get reads an item of this user from its files.
func (s *Store) Get(user, id string) (*Item, error) {
	it, edited, err := s.read(user, id)
	if err != nil || !edited {
		return it, err
	}
	// Changed by hand: record it, with a new version, before anyone builds on it.
	return s.Update(user, id, func(*Item) error { return nil })
}

// Update is the only way an existing item changes. It holds the item's lock,
// reads the files afresh, applies change and writes the result, so a background
// job can never write back something it read before the user's last edit.
func (s *Store) Update(user, id string, change func(*Item) error) (*Item, error) {
	if err := s.Check(); err != nil {
		return nil, err
	}
	defer s.lock(id)()
	it, edited, err := s.read(user, id)
	if err != nil {
		return nil, err
	}
	before, stateBefore := signature(it), encodeValue(it.State)
	if err := change(it); err != nil {
		return it, err
	}
	content := edited || signature(it) != before
	if !content && encodeValue(it.State) == stateBefore {
		return it, nil
	}
	if content {
		it.State.Version++
		it.Updated = time.Now().UTC().Truncate(time.Second)
	}
	if err := save(it); err != nil {
		return nil, err
	}
	if err := s.index(it); err != nil {
		return nil, err
	}
	s.OnSave(it, content)
	return it, nil
}

// Delete removes an item and its folder for good.
func (s *Store) Delete(user, id string) error {
	if err := s.Check(); err != nil {
		return err
	}
	defer s.lock(id)()
	it, _, err := s.read(user, id)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(it.dir); err != nil {
		return err
	}
	if err := s.unindex(id); err != nil {
		return err
	}
	s.OnDelete(user, id)
	return nil
}
