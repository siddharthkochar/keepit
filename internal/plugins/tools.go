package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"keepit/internal/store"
)

// Downloaders are the tools that are kept up to date, with their pip names.
var Downloaders = map[string]string{"yt-dlp": "yt-dlp[default]", "gallery-dl": "gallery-dl"}

var downloaderProject = map[string]string{"yt-dlp": "yt-dlp", "gallery-dl": "gallery_dl"}

type toolState struct {
	Current  string    `json:"current"`
	Previous string    `json:"previous"`
	Checked  time.Time `json:"checked"`
	Error    string    `json:"error,omitempty"`
}

// Tools finds the downloaders: the newest version installed under config/tools,
// otherwise the one on the PATH.
type Tools struct {
	dir      string
	mu       sync.Mutex
	updating sync.Mutex
	state    toolState
	// Latest and Install are replaced in tests.
	Latest  func(ctx context.Context, project string) (string, error)
	Install func(ctx context.Context, dir string, packages []string) error
}

func OpenTools(dir string) *Tools {
	t := &Tools{dir: dir, Latest: latestOnPyPI, Install: installWithPip}
	if data, err := os.ReadFile(filepath.Join(dir, "current.json")); err == nil {
		json.Unmarshal(data, &t.state)
	}
	return t
}

func binary(dir, name string) string { return filepath.Join(dir, "bin", name) }

// Path is the program to run for a tool.
func (t *Tools) Path(name string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.state.Current != "" {
		path := binary(filepath.Join(t.dir, t.state.Current), name)
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return name
}

func (t *Tools) Paths() map[string]string {
	paths := map[string]string{}
	for name := range Downloaders {
		paths[name] = t.Path(name)
	}
	paths["ffmpeg"] = "ffmpeg"
	return paths
}

// Version runs "tool --version", which also serves as the smoke test.
func Version(ctx context.Context, path string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--version")
	Group(cmd)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	version := strings.TrimSpace(string(out))
	if version == "" || len(version) > 40 {
		return "", fmt.Errorf("unexpected version output from %s", path)
	}
	return version, nil
}

// Checked is when an update was last looked for, and what went wrong then.
func (t *Tools) Checked() (time.Time, string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.state.Checked, t.state.Error
}

// comparable removes leading zeros: the tool says 2026.01.05, the index 2026.1.5.
func comparableVersion(v string) string {
	parts := strings.Split(v, ".")
	for i, p := range parts {
		if trimmed := strings.TrimLeft(p, "0"); trimmed != "" {
			parts[i] = trimmed
		}
	}
	return strings.Join(parts, ".")
}

// Update installs newer downloader versions into a new folder, tries them and
// only then switches to it. The folder used before is kept.
func (t *Tools) Update(ctx context.Context) error {
	t.updating.Lock()
	defer t.updating.Unlock()
	err := t.update(ctx)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.state.Checked = time.Now().UTC().Truncate(time.Second)
	t.state.Error = ""
	if err != nil {
		t.state.Error = err.Error()
	}
	return errors.Join(err, t.save())
}

func (t *Tools) update(ctx context.Context) error {
	wanted := map[string]string{}
	newer := false
	for name := range Downloaders {
		latest, err := t.Latest(ctx, downloaderProject[name])
		if err != nil {
			return fmt.Errorf("could not look up %s: %w", name, err)
		}
		wanted[name] = latest
		installed, err := Version(ctx, t.Path(name))
		newer = newer || err != nil || comparableVersion(installed) != comparableVersion(latest)
	}
	if !newer {
		return nil
	}
	folder := time.Now().UTC().Format("20060102-150405")
	dir := filepath.Join(t.dir, folder)
	var packages []string
	for name, pip := range Downloaders {
		packages = append(packages, pip+"=="+wanted[name])
	}
	err := t.Install(ctx, dir, packages)
	for name := range Downloaders {
		if err == nil {
			_, err = Version(ctx, binary(dir, name))
		}
	}
	if err != nil {
		os.RemoveAll(dir)
		return fmt.Errorf("the new version did not work and was not used: %w", err)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if old := t.state.Previous; old != "" && old != folder {
		os.RemoveAll(filepath.Join(t.dir, old))
	}
	t.state.Previous, t.state.Current = t.state.Current, folder
	return nil
}

// Verify falls back to the previous version if the current one does not start.
func (t *Tools) Verify(ctx context.Context, name string) {
	path := t.Path(name)
	if path == name {
		return
	}
	if _, err := Version(ctx, path); err == nil || ctx.Err() != nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if path != binary(filepath.Join(t.dir, t.state.Current), name) {
		return
	}
	// with no previous folder this returns to the program on the PATH
	t.state.Current, t.state.Previous = t.state.Previous, ""
	t.state.Error = "The new " + name + " stopped working; the previous one is used again."
	t.save()
}

func (t *Tools) save() error {
	if err := os.MkdirAll(t.dir, 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(t.state)
	if err != nil {
		return err
	}
	return store.WriteAtomic(filepath.Join(t.dir, "current.json"), data)
}

func latestOnPyPI(ctx context.Context, project string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://pypi.org/pypi/"+project+"/json", nil)
	if err != nil {
		return "", err
	}
	request.Header.Set("User-Agent", "KeepIt/1.0")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status %d", response.StatusCode)
	}
	var body struct {
		Info struct {
			Version string `json:"version"`
		} `json:"info"`
	}
	err = json.NewDecoder(response.Body).Decode(&body)
	return body.Info.Version, err
}

func installWithPip(ctx context.Context, dir string, packages []string) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	steps := [][]string{
		{"python3", "-m", "venv", "--copies", dir},
		append([]string{binary(dir, "python"), "-m", "pip", "install", "--quiet", "--no-cache-dir", "--disable-pip-version-check"}, packages...),
	}
	for _, args := range steps {
		cmd := exec.CommandContext(ctx, args[0], args[1:]...)
		Group(cmd)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("%w: %.500s", err, out)
		}
	}
	return nil
}
