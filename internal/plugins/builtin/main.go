// Package builtin holds the plugins written in Go. They run as "keepit plugin
// <name>" and follow the same rules as any other plugin.
package builtin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"strings"

	"golang.org/x/net/html"

	"keepit/internal/plugins"
)

var handlers = map[string]func(context.Context, plugins.Request, io.Writer) plugins.Result{
	"reddit":    reddit,
	"github":    github,
	"x":         xPost,
	"ytdlp":     ytdlp,
	"gallerydl": galleryDL,
}

// Run is the whole life of one plugin process; it returns the exit code.
func Run(name string, in io.Reader, out, errOut io.Writer) int {
	handler, ok := handlers[name]
	if !ok {
		fmt.Fprintln(errOut, "unknown plugin "+name)
		return 2
	}
	var request plugins.Request
	if err := json.NewDecoder(in).Decode(&request); err != nil {
		fmt.Fprintln(errOut, err)
		return 2
	}
	if err := json.NewEncoder(out).Encode(handler(context.Background(), request, errOut)); err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}
	return 0
}

func failed(message string, permanent bool) plugins.Result {
	return plugins.Result{Error: message, Permanent: permanent}
}

func document(request plugins.Request) (*html.Node, *url.URL, error) {
	base, err := url.Parse(request.URL)
	if err != nil {
		return nil, nil, err
	}
	file, err := os.Open(request.HTMLFile)
	if err != nil {
		return nil, nil, err
	}
	defer file.Close()
	root, err := html.Parse(file)
	return root, base, err
}

// tool runs yt-dlp or gallery-dl. The error carries what it printed.
func tool(ctx context.Context, request plugins.Request, name string, stdout io.Writer, args ...string) error {
	cmd := exec.CommandContext(ctx, request.Tools[name], args...)
	var errText tail
	cmd.Stdout, cmd.Stderr = stdout, &errText
	if err := cmd.Run(); err != nil {
		return errors.New(strings.TrimSpace(err.Error() + "\n" + string(errText)))
	}
	return nil
}

// tail keeps the end of a tool's error output.
type tail []byte

func (t *tail) Write(p []byte) (int, error) {
	*t = append(*t, p...)
	if len(*t) > 8<<10 {
		*t = (*t)[len(*t)-8<<10:]
	}
	return len(p), nil
}
