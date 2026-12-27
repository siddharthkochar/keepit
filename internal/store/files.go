package store

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// WriteAtomic writes a temporary file, syncs it and renames it over the target,
// so a power cut leaves either the old file or the new one.
func WriteAtomic(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// NewID is a sortable random id (ULID layout), upper case only so that it is
// safe on file systems that ignore case.
func NewID() string {
	var b [26]byte
	ms := uint64(time.Now().UnixMilli())
	for i := 9; i >= 0; i-- {
		b[i] = crockford[ms%32]
		ms /= 32
	}
	var r [16]byte
	rand.Read(r[:])
	for i := range r {
		b[10+i] = crockford[r[i]%32]
	}
	return string(b[:])
}

// ValidID accepts only ids made by NewID, so an id can never walk out of a folder.
func ValidID(id string) bool {
	return len(id) == 26 && strings.Trim(id, crockford) == ""
}

// SafeName makes a file name that NTFS, ext4 and a browser all accept.
func SafeName(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`<>:"/\|?*`, r) || r == utf8.RuneError {
			return '_'
		}
		return r
	}, strings.TrimSpace(name))
	ext := filepath.Ext(name)
	if len(ext) > 12 {
		ext = ""
	}
	stem := strings.TrimSuffix(name, ext)
	for len(stem)+len(ext) > 100 {
		_, size := utf8.DecodeLastRuneInString(stem)
		stem = stem[:len(stem)-size]
	}
	name = strings.TrimRight(stem+ext, ". ")
	if name == "" {
		return "file"
	}
	return name
}
