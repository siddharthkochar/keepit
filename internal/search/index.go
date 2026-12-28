// Package search keeps one compact search file per user in config/, one line
// per saved version of an item, and searches it with fzf and ripgrep.
package search

import (
	"bufio"
	"crypto/sha256"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"keepit/internal/store"
)

// Doc is what can be found about one item.
type Doc struct {
	ID    string
	Title string
	Tags  []string
	Site  string
	Files []string
	Text  string
}

const (
	maxText = 100_000
	// newline stands in for line breaks inside a record
	newline = "\x1f"
)

type entry struct {
	seq   uint64
	sum   [32]byte
	title string
	tags  []string
	// lower case copies, ready to compare
	lowTitle, meta, files string
}

type userFile struct {
	mu      sync.RWMutex
	path    string
	seq     uint64
	records int
	live    map[string]*entry
	list    []byte // fzf input, rebuilt after a change
}

// Index is all users' search files.
type Index struct {
	dir   string
	mu    sync.Mutex
	users map[string]*userFile
}

func Open(dir string) (*Index, error) {
	return &Index{dir: dir, users: map[string]*userFile{}}, os.MkdirAll(dir, 0o700)
}

// Warm reads every search file once, so the first search is as quick as later ones.
func (x *Index) Warm() error {
	files, err := filepath.Glob(filepath.Join(x.dir, "*.tsv"))
	if err != nil {
		return err
	}
	for _, path := range files {
		if _, err := x.user(strings.TrimSuffix(filepath.Base(path), ".tsv")); err != nil {
			return err
		}
	}
	return nil
}

func (x *Index) user(id string) (*userFile, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if u := x.users[id]; u != nil {
		return u, nil
	}
	if !store.ValidID(id) {
		return nil, errors.New("invalid user id")
	}
	u := &userFile{path: filepath.Join(x.dir, id+".tsv"), live: map[string]*entry{}}
	if err := u.load(); err != nil {
		return nil, err
	}
	x.users[id] = u
	return u, nil
}

// eachLine calls visit for every complete line of the file.
func eachLine(path string, visit func(line string) error) error {
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer file.Close()
	reader := bufio.NewReaderSize(file, 64<<10)
	for {
		line, err := reader.ReadString('\n')
		if errors.Is(err, io.EOF) {
			return nil // a half written last line is ignored
		}
		if err != nil {
			return err
		}
		if err := visit(strings.TrimSuffix(line, "\n")); err != nil {
			return err
		}
	}
}

// A record is id, sequence number, title, tags, site, file names, text. A
// record with only the first two fields says the item is gone.
func (u *userFile) load() error {
	torn := false
	if info, err := os.Stat(u.path); err == nil && info.Size() > 0 {
		last := make([]byte, 1)
		file, err := os.Open(u.path)
		if err != nil {
			return err
		}
		_, err = file.ReadAt(last, info.Size()-1)
		file.Close()
		if err != nil {
			return err
		}
		torn = last[0] != '\n'
	}
	err := eachLine(u.path, func(line string) error {
		u.records++
		fields := strings.Split(line, "\t")
		if len(fields) < 2 {
			return nil
		}
		seq, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			return nil
		}
		u.seq = max(u.seq, seq)
		if len(fields) != 7 {
			delete(u.live, fields[0])
			return nil
		}
		u.live[fields[0]] = newEntry(seq, fields[2:])
		return nil
	})
	if err == nil && torn {
		err = u.compact() // so the next record does not join the broken one
	}
	return err
}

func newEntry(seq uint64, fields []string) *entry {
	e := &entry{seq: seq, sum: sha256.Sum256([]byte(strings.Join(fields, "\t"))), title: fields[0],
		tags: strings.Fields(fields[1]), lowTitle: strings.ToLower(fields[0]), files: strings.ToLower(fields[3])}
	e.meta = strings.ToLower(fields[0] + " " + fields[1] + " " + fields[2])
	return e
}

var flatten = strings.NewReplacer("\t", " ", "\r\n", newline, "\n", newline, "\r", " ", "\x00", "")

func (d Doc) fields() []string {
	text := d.Text
	if len(text) > maxText {
		text = strings.ToValidUTF8(text[:maxText], "")
	}
	fields := []string{d.Title, strings.Join(d.Tags, " "), d.Site, strings.Join(d.Files, " "), text}
	for i := range fields {
		fields[i] = flatten.Replace(fields[i])
	}
	return fields
}

func (u *userFile) append(line string) error {
	file, err := os.OpenFile(u.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = file.WriteString(line + "\n")
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	u.records++
	u.list = nil
	if err == nil && u.records > 2*len(u.live)+200 {
		err = u.compact()
	}
	return err
}

// compact rewrites the file with only the current records.
func (u *userFile) compact() error {
	var b strings.Builder
	records := 0
	err := eachLine(u.path, func(line string) error {
		fields := strings.SplitN(line, "\t", 3)
		if len(fields) < 3 {
			return nil
		}
		if e := u.live[fields[0]]; e != nil && fields[1] == strconv.FormatUint(e.seq, 10) {
			b.WriteString(line + "\n")
			records++
		}
		return nil
	})
	if err != nil {
		return err
	}
	u.records = records
	return store.WriteAtomic(u.path, []byte(b.String()))
}

// Put records the current content of an item.
func (x *Index) Put(user string, d Doc) error {
	u, err := x.user(user)
	if err != nil {
		return err
	}
	fields := d.fields()
	u.mu.Lock()
	defer u.mu.Unlock()
	next := newEntry(u.seq+1, fields)
	if old := u.live[d.ID]; old != nil && old.sum == next.sum {
		return nil
	}
	u.seq++
	u.live[d.ID] = next
	return u.append(d.ID + "\t" + strconv.FormatUint(u.seq, 10) + "\t" + strings.Join(fields, "\t"))
}

func (x *Index) Remove(user, id string) error {
	u, err := x.user(user)
	if err != nil {
		return err
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.live[id] == nil {
		return nil
	}
	u.seq++
	delete(u.live, id)
	return u.append(id + "\t" + strconv.FormatUint(u.seq, 10))
}
