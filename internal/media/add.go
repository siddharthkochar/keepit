package media

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"

	"keepit/internal/store"
)

// Prepared is a file that has been examined and is ready to move into an item.
type Prepared struct {
	store.Media
	kind  Kind
	path  string
	thumb string
}

// Prepare examines a file in a temporary folder: type, checksum, size, preview.
// It does the slow work before the item is locked.
func Prepare(ctx context.Context, path, name, key string) (Prepared, error) {
	kind, err := Sniff(path)
	if err != nil {
		return Prepared{}, err
	}
	// A file that ffmpeg cannot fix or read is still worth keeping.
	FastStart(ctx, path, kind)
	p := Prepared{path: path, kind: kind, Media: store.Media{Type: kind.Type, Mime: kind.Mime, Key: key}}
	if p.Size, p.Hash, err = checksum(path); err != nil {
		return p, err
	}
	if info, err := Probe(ctx, path, kind); err == nil {
		p.Width, p.Height, p.Duration = info.Width, info.Height, info.Duration
	}
	thumb := path + ".thumb.jpg"
	if Thumbnail(ctx, path, kind, p.Duration, thumb) == nil {
		p.thumb, p.Thumb = thumb, true
	}
	p.Name = store.SafeName(name)
	if ext := filepath.Ext(p.Name); kind.Ext != "" && !sameExtension(ext, kind.Ext) {
		p.Name = store.SafeName(strings.TrimSuffix(p.Name, ext) + kind.Ext)
	}
	return p, ctx.Err()
}

func sameExtension(have, want string) bool {
	have = strings.ToLower(have)
	return have == want || (have == ".jpeg" && want == ".jpg") || (have == ".m4v" && want == ".mp4")
}

// MoveInto puts the file into the item. Call it inside store.Update.
func (p Prepared) MoveInto(it *store.Item) error {
	m := p.Media
	m.ID = it.NewMediaID()
	m.File = m.ID + "-" + m.Name
	target := store.MediaPath(it, m)
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	if err := os.Rename(p.path, target); err != nil {
		return err
	}
	if p.thumb != "" {
		thumb := store.ThumbPath(it, m.ID)
		if err := os.MkdirAll(filepath.Dir(thumb), 0o700); err != nil {
			return err
		}
		if err := os.Rename(p.thumb, thumb); err != nil {
			return err
		}
	}
	it.Media = append(it.Media, m)
	return nil
}

func checksum(path string) (int64, string, error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer file.Close()
	sum := sha256.New()
	size, err := io.Copy(sum, file)
	return size, hex.EncodeToString(sum.Sum(nil)[:16]), err
}

// Describe is used by a rescan for files put into an item by hand.
func Describe(it *store.Item, path string) (store.Media, error) {
	var m store.Media
	kind, err := Sniff(path)
	if err != nil {
		return m, err
	}
	name := filepath.Base(path)
	size, hash, err := checksum(path)
	if err != nil {
		return m, err
	}
	m = store.Media{ID: it.NewMediaID(), File: name, Name: name, Type: kind.Type, Mime: kind.Mime, Size: size, Hash: hash}
	if info, err := Probe(context.Background(), path, kind); err == nil {
		m.Width, m.Height, m.Duration = info.Width, info.Height, info.Duration
	}
	m.Thumb = Thumbnail(context.Background(), path, kind, m.Duration, store.ThumbPath(it, m.ID)) == nil
	return m, nil
}
