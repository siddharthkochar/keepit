package plugins

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Manifest describes one plugin (manifest.json in its folder).
type Manifest struct {
	Name    string   `json:"name"`
	Version string   `json:"version"`
	Hosts   []string `json:"hosts"`   // "example.com" also covers subdomains; "*" is any site
	Returns []string `json:"returns"` // "text", "images", "video"
	// Command is the program and its arguments. "keepit" means this program and
	// "{dir}" the plugin's folder.
	Command        []string `json:"command"`
	HTML           bool     `json:"html"` // the server fetches the page and passes it in htmlFile
	TimeoutSeconds int      `json:"timeoutSeconds"`
	// AlwaysVideo: every page of these sites has a video.
	AlwaysVideo bool `json:"alwaysVideo"`
	// VideoOnFailure: try for a video even when the page could not be read.
	VideoOnFailure bool `json:"videoOnFailure"`
	dir            string
}

// Set is the installed plugins; earlier ones win when two fit equally well.
type Set []Manifest

func (m Manifest) fit(host string) int {
	best := 0
	for _, h := range m.Hosts {
		if h == "*" {
			best = max(best, 1)
		} else if host == h || strings.HasSuffix(host, "."+h) {
			best = max(best, 2)
		}
	}
	return best
}

// For picks the plugin for a site and a part; one that names the site beats "*".
func (s Set) For(host, part string) (Manifest, bool) {
	var chosen Manifest
	best := 0
	for _, m := range s {
		if fit := m.fit(host); fit > best && slices.Contains(m.Returns, part) {
			chosen, best = m, fit
		}
	}
	return chosen, best > 0
}

// Specific reports whether a plugin names this site.
func (m Manifest) Specific(host string) bool { return m.fit(host) == 2 }

func readManifest(data []byte, dir string) (Manifest, error) {
	m := Manifest{dir: dir}
	if err := json.Unmarshal(data, &m); err != nil {
		return m, err
	}
	if m.Name == "" || len(m.Command) == 0 {
		return m, errors.New("a manifest needs a name and a command")
	}
	if m.TimeoutSeconds <= 0 {
		m.TimeoutSeconds = 120
	}
	return m, nil
}

// Load reads the administrator's plugins from installed (one folder each) and
// the built-in ones from builtin, whose scripts are copied into unpack.
func Load(builtin fs.FS, unpack, installed string) (Set, []error) {
	var set Set
	var problems []error
	add := func(data []byte, dir, name string) {
		m, err := readManifest(data, dir)
		if err != nil {
			problems = append(problems, fmt.Errorf("plugin %s: %w", name, err))
			return
		}
		set = append(set, m)
	}
	entries, err := os.ReadDir(installed)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		problems = append(problems, err)
	}
	for _, e := range entries {
		dir := filepath.Join(installed, e.Name())
		if data, err := os.ReadFile(filepath.Join(dir, "manifest.json")); err == nil {
			add(data, dir, e.Name())
		}
	}
	err = fs.WalkDir(builtin, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(builtin, path)
		if err != nil {
			return err
		}
		target := filepath.Join(unpack, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		if d.Name() != "manifest.json" {
			return os.WriteFile(target, data, 0o600)
		}
		add(data, filepath.Dir(target), path)
		return nil
	})
	if err != nil {
		problems = append(problems, err)
	}
	return set, problems
}
