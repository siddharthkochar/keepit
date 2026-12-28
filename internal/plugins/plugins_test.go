package plugins

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func script(t *testing.T, body string) Manifest {
	dir := t.TempDir()
	path := filepath.Join(dir, "run.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	return Manifest{Name: "t", Command: []string{path}, TimeoutSeconds: 1}
}

func run(t *testing.T, m Manifest, limit int64) (Result, error) {
	request := Request{URL: "http://a.example", OutDir: t.TempDir(), Proxy: "http://p:1"}
	return Runner{}.Run(context.Background(), m, request, limit, nil)
}

func TestResultAndEnvironment(t *testing.T) {
	m := script(t, `echo "keepit-progress 0.5" >&2; printf '{"title":"%s|%s|%s"}' "$https_proxy" "$NO_PROXY" "$SSH_AUTH_SOCK"`)
	t.Setenv("NO_PROXY", "localhost")
	t.Setenv("SSH_AUTH_SOCK", "/secret")
	var progress float64
	result, err := Runner{}.Run(context.Background(), m, Request{OutDir: t.TempDir(), Proxy: "http://p:1"}, 1<<20, func(f float64) { progress = f })
	if err != nil || result.Title != "http://p:1||" || progress != 0.5 {
		t.Fatal(result.Title, err, progress)
	}
}

func TestTimeoutKillsChildren(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	m := script(t, "sleep 30 &\necho $! > "+pidFile+"\nwait\n")
	started := time.Now()
	_, err := run(t, m, 1<<20)
	if !errors.Is(err, ErrTimeout) || time.Since(started) > 4*time.Second {
		t.Fatal(err, time.Since(started))
	}
	data, _ := os.ReadFile(pidFile)
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	for wait := time.Now().Add(3 * time.Second); ; {
		state, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) || err != nil || strings.Contains(string(state), ") Z ") {
			return
		}
		if time.Now().After(wait) {
			t.Fatal("the child process is still running")
		}
		<-time.After(20 * time.Millisecond)
	}
}

func TestOutputAndDiskLimits(t *testing.T) {
	m := script(t, "yes aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n")
	m.TimeoutSeconds = 20
	if _, err := run(t, m, 1<<20); !errors.Is(err, errOutput) {
		t.Error("output:", err)
	}
	m = script(t, "head -c 3000000 /dev/zero > big\nsleep 10\n")
	m.TimeoutSeconds = 20
	if _, err := run(t, m, 1<<20); !errors.Is(err, ErrTooBig) {
		t.Error("disk:", err)
	}
}

func TestPickByHost(t *testing.T) {
	set := Set{{Name: "page", Hosts: []string{"*"}, Returns: []string{"text"}}, {Name: "reddit", Hosts: []string{"reddit.com"}, Returns: []string{"text"}}}
	for host, want := range map[string]string{"reddit.com": "reddit", "old.reddit.com": "reddit", "notreddit.com": "page", "a.example": "page"} {
		if m, ok := set.For(host, "text"); !ok || m.Name != want {
			t.Error(host, m.Name)
		}
	}
}

// fakeInstall writes programs that print a version, or fail.
func fakeInstall(t *testing.T, version string, works bool) func(context.Context, string, []string) error {
	return func(_ context.Context, dir string, packages []string) error {
		if len(packages) != 2 {
			t.Error(packages)
		}
		os.MkdirAll(filepath.Join(dir, "bin"), 0o700)
		body := "#!/bin/sh\necho " + version + "\n"
		if !works {
			body = "#!/bin/sh\nexit 1\n"
		}
		for name := range Downloaders {
			os.WriteFile(binary(dir, name), []byte(body), 0o700)
		}
		return nil
	}
}

func TestBrokenUpdateFallsBack(t *testing.T) {
	ctx := context.Background()
	tools := OpenTools(t.TempDir())
	version := func() string {
		v, _ := Version(ctx, tools.Path("yt-dlp"))
		return v
	}
	update := func(latest string, works bool) error {
		tools.Latest = func(context.Context, string) (string, error) { return latest, nil }
		tools.Install = fakeInstall(t, latest, works)
		// folders are named by the second
		<-time.After(1100 * time.Millisecond)
		return tools.Update(ctx)
	}
	if err := update("2030.01.01", true); err != nil || version() != "2030.01.01" {
		t.Fatal(err, version())
	}
	if err := update("2030.02.02", false); err == nil || version() != "2030.01.01" {
		t.Fatal("a broken version was used", err, version())
	}
	if _, problem := tools.Checked(); problem == "" {
		t.Error("the problem is not reported")
	}
	if err := update("2030.03.03", true); err != nil || version() != "2030.03.03" {
		t.Fatal(err, version())
	}
	// it breaks later, in use
	os.WriteFile(tools.Path("yt-dlp"), []byte("#!/bin/sh\nexit 1\n"), 0o700)
	tools.Verify(ctx, "yt-dlp")
	if version() != "2030.01.01" {
		t.Fatal("no fall back to the previous one:", version())
	}
	if again := OpenTools(tools.dir); again.Path("yt-dlp") != tools.Path("yt-dlp") {
		t.Error("the choice was not remembered")
	}
}
