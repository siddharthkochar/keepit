package builtin

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/url"
	"regexp"
	"strings"

	"keepit/internal/plugins"
)

var statusID = regexp.MustCompile(`/status/(\d+)`)

type galleryEntry struct {
	url  string
	info map[string]any
}

// gallery asks gallery-dl to describe a post without downloading anything.
func gallery(ctx context.Context, request plugins.Request, options ...string) ([]galleryEntry, error) {
	var out bytes.Buffer
	args := append([]string{"--config-ignore", "--proxy", request.Proxy, "--dump-json"}, options...)
	if err := tool(ctx, request, "gallery-dl", &out, append(args, "--", request.URL)...); err != nil {
		return nil, err
	}
	var raw [][]json.RawMessage
	if err := json.Unmarshal(out.Bytes(), &raw); err != nil {
		return nil, err
	}
	var entries []galleryEntry
	for _, fields := range raw {
		if len(fields) < 2 {
			continue
		}
		var entry galleryEntry
		json.Unmarshal(fields[len(fields)-2], &entry.url) // files are [3, address, details]
		if err := json.Unmarshal(fields[len(fields)-1], &entry.info); err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// reported is the error gallery-dl puts into its JSON output.
func reported(entries []galleryEntry) string {
	for _, e := range entries {
		if name, ok := e.info["error"].(string); ok {
			message, _ := e.info["message"].(string)
			return name + ": " + message
		}
	}
	return ""
}

func text(info map[string]any, names ...string) string {
	for _, name := range names {
		if s, ok := info[name].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func number(info map[string]any, name string) string {
	switch v := info[name].(type) {
	case json.Number:
		return v.String()
	case string:
		return v
	}
	return ""
}

var videoFile = regexp.MustCompile(`(?i)\.(mp4|webm|mov|m3u8)(\?|$)`)

func firstLine(s string, length int) string {
	s, _, _ = strings.Cut(s, "\n")
	if runes := []rune(s); len(runes) > length {
		return strings.TrimSpace(string(runes[:length])) + "…"
	}
	return s
}

// xPost saves the post itself: its words and pictures. A link inside the post is
// never followed.
func xPost(ctx context.Context, request plugins.Request, _ io.Writer) plugins.Result {
	found := statusID.FindStringSubmatch(request.URL)
	if found == nil {
		return failed("Only single posts can be saved from X.", true)
	}
	entries, err := gallery(ctx, request, "-o", "text-tweets=true")
	if err != nil {
		message, permanent := plugins.Reason(err.Error())
		return failed(message, permanent)
	}
	var result plugins.Result
	for _, e := range entries {
		// ids are too large for a float, so they are compared as printed
		if id := text(e.info, "tweet_id_str"); id != "" && id != found[1] {
			continue
		}
		if author, ok := e.info["author"].(map[string]any); ok && result.Text == "" {
			content := text(e.info, "content")
			name := text(author, "nick", "name")
			result.Text = content
			result.Title = name
			if content != "" {
				result.Title = name + ": " + firstLine(content, 80)
			}
		}
		if e.url == "" || !strings.HasPrefix(e.url, "https://") {
			continue
		}
		u, err := url.Parse(e.url)
		if err != nil {
			continue
		}
		switch {
		case text(e.info, "type") == "video" || videoFile.MatchString(e.url):
			result.HasVideo = true
		case u.Host == "pbs.twimg.com":
			result.Media = append(result.Media, plugins.Media{Type: "image", URL: e.url})
		}
	}
	if result.Title == "" && len(result.Media) == 0 && !result.HasVideo {
		message, permanent := plugins.Reason(reported(entries))
		if reported(entries) == "" {
			message, permanent = "X did not return this post.", false
		}
		return failed(message, permanent)
	}
	return result
}
