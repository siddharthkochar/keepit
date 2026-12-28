package builtin

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"keepit/internal/plugins"
)

func page(t *testing.T, name, url string, fromBrowser bool) plugins.Request {
	return plugins.Request{URL: url, HTMLFile: "../../../testdata/" + name, FromBrowser: fromBrowser, OutDir: t.TempDir()}
}

func TestRedditPost(t *testing.T) {
	r := reddit(context.Background(), page(t, "reddit-post.html", "https://www.reddit.com/r/selfhosted/comments/abc/x/", true), io.Discard)
	if r.Title != "My Pi runs everything & more" || r.Error != "" {
		t.Fatalf("%+v", r)
	}
	for _, want := range []string{"the **body** of the post", "- one\n- two", "## Comments", "**bob**\n\nNice setup.", "> **alice**\n> \n> Thank you!"} {
		if !strings.Contains(r.Text, want) {
			t.Errorf("missing %q in:\n%s", want, r.Text)
		}
	}
	if strings.Contains(r.Text, "3h ago") {
		t.Error("comment header kept")
	}
	var urls []string
	for _, m := range r.Media {
		urls = append(urls, m.URL)
	}
	if !slices.Equal(urls, []string{"https://i.redd.it/aaa111.jpg", "https://i.redd.it/bbb222.png"}) {
		t.Error(urls)
	}
}

func TestRedditChallengeNeedsBrowser(t *testing.T) {
	r := reddit(context.Background(), page(t, "reddit-challenge.html", "https://www.reddit.com/r/a/comments/b/c/", false), io.Discard)
	if !r.NeedsBrowser || !r.Permanent || !strings.Contains(r.Error, "Save to KeepIt") {
		t.Fatalf("%+v", r)
	}
}

func TestGitHubReadme(t *testing.T) {
	r := github(context.Background(), page(t, "github-repo.html", "https://github.com/someone/tool", false), io.Discard)
	if r.Title != "someone/tool: A small tool" {
		t.Error(r.Title)
	}
	for _, want := range []string{"# Tool", "[the docs](https://github.com/someone/tool/blob/HEAD/docs/usage.md)", "tool --help"} {
		if !strings.Contains(r.Text, want) {
			t.Errorf("missing %q in:\n%s", want, r.Text)
		}
	}
	if len(r.Media) != 1 || r.Media[0].URL != "https://github.com/someone/tool/raw/HEAD/shot.png" {
		t.Error(r.Media)
	}
}

// fakeTool stands in for yt-dlp or gallery-dl: it records its arguments.
func fakeTool(t *testing.T, output string) (path string, args func() []string) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "out"), []byte(output), 0o600)
	path = filepath.Join(dir, "tool")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + dir + "/args\ncat " + dir + "/out\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return path, func() []string {
		data, _ := os.ReadFile(filepath.Join(dir, "args"))
		return strings.Split(strings.TrimSpace(string(data)), "\n")
	}
}

const tweet = `[[2, {"tweet_id": 1234567890123456789, "tweet_id_str": "1234567890123456789"}],
 [2, {"content": "look at this https://elsewhere.example/a", "author": {"nick": "Ann", "name": "ann"}, "tweet_id_str": "1234567890123456789"}],
 [3, "https://pbs.twimg.com/media/abc?format=jpg&name=orig", {"tweet_id_str": "1234567890123456789", "type": "photo", "author": {"nick": "Ann"}}],
 [3, "https://video.twimg.com/ext_tw_video/1/v.mp4?tag=1", {"tweet_id_str": "1234567890123456789", "type": "video", "author": {"nick": "Ann"}}],
 [3, "https://pbs.twimg.com/media/reply.jpg", {"tweet_id_str": "999", "type": "photo", "author": {"nick": "Bo"}}]]`

func TestXUsesGalleryDLAndDoesNotFollowLinks(t *testing.T) {
	path, args := fakeTool(t, tweet)
	request := plugins.Request{URL: "https://x.com/ann/status/1234567890123456789", Proxy: "http://p", Tools: map[string]string{"gallery-dl": path}}
	r := xPost(context.Background(), request, io.Discard)
	if r.Error != "" || r.Title != "Ann: look at this https://elsewhere.example/a" || !r.HasVideo || len(r.Media) != 1 {
		t.Fatalf("%+v", r)
	}
	got := args()
	if got[0] != "--config-ignore" || !slices.Contains(got, "text-tweets=true") || got[len(got)-2] != "--" || got[len(got)-1] != request.URL {
		t.Error(got)
	}
}

func TestSuspendedAccount(t *testing.T) {
	path, _ := fakeTool(t, `[[-1, {"error": "UserUnavailable", "message": "Account suspended"}]]`)
	r := xPost(context.Background(), plugins.Request{URL: "https://x.com/a/status/1", Tools: map[string]string{"gallery-dl": path}}, io.Discard)
	if r.Error != "The account is suspended." || !r.Permanent {
		t.Fatalf("%+v", r)
	}
}

func TestYtdlpArguments(t *testing.T) {
	request := plugins.Request{URL: "https://x.com/a/status/1", Proxy: "http://u:p@127.0.0.1:1", MaxHeight: 720, MaxMB: 500,
		OutDir: "/out", Tools: map[string]string{"ffmpeg": "ffmpeg"}}
	got := downloadArgs(request)
	joined := strings.Join(got, "\n")
	for _, want := range []string{"--ignore-config\n", "--proxy\nhttp://u:p@127.0.0.1:1\n", "--downloader\nnative\n", "--use-extractors\ntwitter\n",
		"--max-filesize\n500M\n", "res:720,vcodec:h264,acodec:aac", "bv*" + nativeOnly + "+ba" + nativeOnly + "/b" + nativeOnly} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q", want)
		}
	}
	if got[len(got)-2] != "--" || got[len(got)-1] != request.URL {
		t.Error("the address must come after --:", got)
	}
	request.URL = "https://youtube.com/watch?v=1"
	if slices.Contains(downloadArgs(request), "--use-extractors") {
		t.Error("only X is restricted")
	}
}

func TestOversizeVideoIsAFailure(t *testing.T) {
	request := plugins.Request{OutDir: t.TempDir(), MaxMB: 1}
	if r := downloaded(request); r.Error == "" || !r.Permanent {
		t.Error("no file must be a failure", r)
	}
	os.WriteFile(filepath.Join(request.OutDir, "video.mp4"), make([]byte, 2<<20), 0o600)
	if r := downloaded(request); !strings.Contains(r.Error, "1 MB") {
		t.Error(r)
	}
}
