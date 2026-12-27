package store

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// Describe fills in type, size and so on of a file found in a media folder.
type Describe func(it *Item, path string) (Media, error)

// Rescan rebuilds the index from the files. It returns the number of items.
func (s *Store) Rescan(user string) (int, error) {
	return s.RescanWith(user, nil)
}

// RescanWith also adds files that someone put into a media folder by hand.
func (s *Store) RescanWith(user string, describe Describe) (int, error) {
	if err := s.Check(); err != nil {
		return 0, err
	}
	users, err := s.users(user)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, u := range users {
		known, err := s.All(u)
		if err != nil {
			return 0, err
		}
		dirs, err := filepath.Glob(filepath.Join(s.UserDir(u), "items", "*", "*", "*"))
		if err != nil {
			return 0, err
		}
		var files map[string][]string
		if describe != nil {
			if files, err = mediaFiles(filepath.Join(s.UserDir(u), "items")); err != nil {
				return 0, err
			}
		}
		found := map[string]bool{}
		for _, dir := range dirs {
			id := filepath.Base(dir)
			if !ValidID(id) {
				continue
			}
			ok, err := s.rescanItem(u, id, dir, files[id], describe)
			if err != nil {
				return 0, err
			}
			if ok {
				found[id] = true
				count++
			}
		}
		for _, ref := range known {
			if found[ref.ID] {
				continue
			}
			if err := s.unindex(ref.ID); err != nil {
				return 0, err
			}
			s.OnDelete(ref.User, ref.ID)
		}
	}
	return count, nil
}

func (s *Store) users(only string) ([]string, error) {
	if only != "" {
		return []string{only}, nil
	}
	entries, err := os.ReadDir(s.data)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && ValidID(e.Name()) {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

func (s *Store) rescanItem(user, id, dir string, files []string, describe Describe) (bool, error) {
	defer s.lock(id)()
	it, edited, err := load(dir, user, id)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, errNoFrontMatter) {
		return false, nil
	}
	if err != nil {
		return false, nil // a damaged item must not stop the rest
	}
	added := false
	for _, name := range files {
		named := func(m Media) bool { return m.File == name }
		if slices.ContainsFunc(it.Media, named) || slices.ContainsFunc(it.State.Removed, func(r Removed) bool { return named(r.Media) }) {
			continue
		}
		m, err := describe(it, filepath.Join(dir, "media", name))
		if err != nil {
			continue
		}
		it.Media = append(it.Media, m)
		added = true
	}
	if edited || added {
		it.State.Version++
		if err := save(it); err != nil {
			return false, err
		}
	}
	if err := s.index(it); err != nil {
		return false, err
	}
	s.OnSave(it, true)
	return true, nil
}

// mediaFiles lists attached files by item id with fd, in one pass.
func mediaFiles(root string) (map[string][]string, error) {
	if _, err := os.Stat(root); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	program, err := exec.LookPath("fd")
	if err != nil {
		program, err = exec.LookPath("fdfind") // the name on Debian
	}
	if err != nil {
		return nil, err
	}
	out, err := exec.Command(program, "--type", "f", "--no-ignore", "--print0", "--base-directory", root).Output()
	if err != nil {
		return nil, err
	}
	files := map[string][]string{}
	for _, path := range strings.Split(string(out), "\x00") {
		// year/month/id/media/name
		parts := strings.Split(filepath.ToSlash(strings.TrimPrefix(path, "./")), "/")
		if len(parts) == 5 && parts[3] == "media" {
			files[parts[2]] = append(files[parts[2]], parts[4])
		}
	}
	return files, nil
}
