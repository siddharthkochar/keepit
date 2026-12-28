package plugins

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	// ProgressPrefix starts a line on a plugin's standard error: "keepit-progress 0.4".
	ProgressPrefix = "keepit-progress "
	maxOutput      = 4 << 20
	maxErrorTail   = 16 << 10
)

var (
	ErrTimeout = errors.New("The site took too long to answer.")
	ErrTooBig  = errors.New("The download is larger than allowed.")
	errOutput  = errors.New("the plugin wrote too much output")
)

// Runner starts plugins.
type Runner struct {
	// Self is this program, used for the built-in plugins written in Go.
	Self string
}

// Environment is what a child process gets: the proxy in every form that tools
// read, no exceptions from it, and no settings of the server's own user.
func Environment(proxy, home string) []string {
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "TMPDIR=" + home, "XDG_CONFIG_HOME=" + home,
		"XDG_CACHE_HOME=" + home, "LANG=C.UTF-8", "PYTHONDONTWRITEBYTECODE=1", "PYTHONNOUSERSITE=1", "NO_PROXY=", "no_proxy="}
	for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"} {
		env = append(env, name+"="+proxy)
	}
	return env
}

// Group makes a command and everything it starts die together on cancel.
func Group(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
}

// limited does not embed the buffer: its ReadFrom would let io.Copy go around the limit.
type limited struct {
	buffer bytes.Buffer
	cancel context.CancelCauseFunc
}

func (l *limited) Write(p []byte) (int, error) {
	if l.buffer.Len()+len(p) > maxOutput {
		l.cancel(errOutput)
		return 0, errOutput
	}
	return l.buffer.Write(p)
}

// Run executes one plugin. It stops it, with all its children, when it runs too
// long, prints too much or puts more than diskLimit bytes into OutDir.
func (r Runner) Run(parent context.Context, m Manifest, request Request, diskLimit int64, progress func(float64)) (Result, error) {
	var result Result
	input, err := json.Marshal(request)
	if err != nil {
		return result, err
	}
	timed, stop := context.WithTimeoutCause(parent, time.Duration(m.TimeoutSeconds)*time.Second, ErrTimeout)
	defer stop()
	ctx, cancel := context.WithCancelCause(timed)
	defer cancel(nil)

	args := make([]string, len(m.Command))
	for i, a := range m.Command {
		args[i] = strings.ReplaceAll(a, "{dir}", m.dir)
	}
	if args[0] == "keepit" {
		args[0] = r.Self
	}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	Group(cmd)
	cmd.Dir = request.OutDir
	cmd.Env = Environment(request.Proxy, request.OutDir)
	cmd.Stdin = bytes.NewReader(input)
	output := &limited{cancel: cancel}
	cmd.Stdout = output
	errorPipe, err := cmd.StderrPipe()
	if err != nil {
		return result, err
	}
	if err := cmd.Start(); err != nil {
		return result, err
	}
	finished := make(chan struct{})
	go watchDisk(ctx, finished, request.OutDir, diskLimit, cancel)
	tail := readErrors(errorPipe, progress)
	err = cmd.Wait()
	close(finished)
	syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // anything it left behind

	if cause := context.Cause(ctx); cause != nil {
		return result, cause
	}
	if jsonErr := json.Unmarshal(output.buffer.Bytes(), &result); jsonErr != nil {
		if err == nil {
			err = jsonErr
		}
		message, permanent := Reason(tail)
		return Result{Error: message, Permanent: permanent}, errors.Join(err, errors.New(tail))
	}
	return result, nil
}

func readErrors(pipe io.Reader, progress func(float64)) string {
	var tail []byte
	reader := bufio.NewReaderSize(pipe, 4096)
	for {
		line, _, err := reader.ReadLine()
		if value, ok := strings.CutPrefix(string(line), ProgressPrefix); ok {
			if fraction, parseErr := strconv.ParseFloat(value, 64); parseErr == nil && progress != nil {
				progress(min(max(fraction, 0), 1))
			}
		} else if len(line) > 0 {
			tail = append(append(tail, line...), '\n')
			if len(tail) > maxErrorTail {
				tail = tail[len(tail)-maxErrorTail:]
			}
		}
		if err != nil {
			return string(tail)
		}
	}
}

// watchDisk runs only while a plugin does.
func watchDisk(ctx context.Context, finished <-chan struct{}, dir string, limit int64, cancel context.CancelCauseFunc) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-finished:
			return
		case <-ticker.C:
			if folderSize(dir) > limit {
				cancel(ErrTooBig)
				return
			}
		}
	}
}

func folderSize(dir string) int64 {
	var total int64
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil // files come and go while the plugin works
	})
	return total
}
