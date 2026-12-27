package builtin

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"keepit/internal/plugins"
)

// Only protocols that yt-dlp downloads itself. Anything else would be handed to
// ffmpeg, which does not have to respect the proxy.
const nativeOnly = `[protocol~='^(https|http|m3u8_native|http_dash_segments)$']`

func commonArgs(request plugins.Request) []string {
	args := []string{"--ignore-config", "--no-playlist", "--no-cache-dir", "--proxy", request.Proxy, "--socket-timeout", "30"}
	if node, err := exec.LookPath("node"); err == nil {
		args = append(args, "--js-runtimes", "node:"+node) // YouTube needs a JavaScript runtime
	}
	if u, err := url.Parse(request.URL); err == nil {
		host := "." + strings.ToLower(u.Hostname())
		if strings.HasSuffix(host, ".x.com") || strings.HasSuffix(host, ".twitter.com") {
			// Only the post's own video: other extractors would follow links in the post.
			args = append(args, "--use-extractors", "twitter")
		}
	}
	return args
}

func downloadArgs(request plugins.Request) []string {
	return append(commonArgs(request),
		"--format", "bv*"+nativeOnly+"+ba"+nativeOnly+"/b"+nativeOnly,
		"--format-sort", "res:"+strconv.Itoa(request.MaxHeight)+",vcodec:h264,acodec:aac",
		"--downloader", "native", "--hls-prefer-native",
		"--match-filters", "!is_live",
		"--max-filesize", strconv.Itoa(request.MaxMB)+"M",
		"--merge-output-format", "mp4",
		"--ffmpeg-location", request.Tools["ffmpeg"],
		"--paths", request.OutDir, "--output", "video.%(ext)s",
		"--newline", "--progress",
		"--progress-template", "download:"+plugins.ProgressPrefix+"%(progress.downloaded_bytes)s %(progress.total_bytes,progress.total_bytes_estimate)s",
		"--", request.URL)
}

// noVideo is what yt-dlp says about a page that simply has none.
func noVideo(message string) bool {
	for _, sign := range []string{"Unsupported URL", "No video could be found", "No video formats found", "no video in this"} {
		if strings.Contains(message, sign) {
			return true
		}
	}
	return false
}

func ytdlpFailure(request plugins.Request, err error) plugins.Result {
	if noVideo(err.Error()) {
		return plugins.Result{}
	}
	message, permanent := plugins.Reason(err.Error())
	return failed(message, permanent)
}

func ytdlp(ctx context.Context, request plugins.Request, errOut io.Writer) plugins.Result {
	if request.Want == "text" {
		return videoDetails(ctx, request)
	}
	reader, writer := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		relayProgress(reader, errOut)
	}()
	err := tool(ctx, request, "yt-dlp", writer, downloadArgs(request)...)
	writer.Close()
	<-done
	if err != nil {
		return ytdlpFailure(request, err)
	}
	return downloaded(request)
}

func relayProgress(in io.Reader, out io.Writer) {
	lines := bufio.NewScanner(in)
	for lines.Scan() {
		rest, ok := strings.CutPrefix(lines.Text(), plugins.ProgressPrefix)
		if !ok {
			continue
		}
		done, total, _ := strings.Cut(rest, " ")
		d, errDone := strconv.ParseFloat(done, 64)
		t, errTotal := strconv.ParseFloat(total, 64)
		if errDone == nil && errTotal == nil && t > 0 {
			fmt.Fprintf(out, "%s%.3f\n", plugins.ProgressPrefix, d/t)
		}
	}
	io.Copy(io.Discard, in)
}

// downloaded checks what arrived: yt-dlp leaves a too large file out and still
// reports success.
func downloaded(request plugins.Request) plugins.Result {
	var best string
	var size int64
	filepath.WalkDir(request.OutDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		if ext != ".mp4" && ext != ".webm" && ext != ".mkv" && ext != ".mov" {
			return nil
		}
		if info, err := os.Stat(path); err == nil && info.Size() > size {
			best, size = path, info.Size()
		}
		return nil
	})
	tooLarge := fmt.Sprintf("The video is larger than the %d MB limit.", request.MaxMB)
	if best == "" {
		return failed("No video was saved. It may be a live stream or larger than the "+strconv.Itoa(request.MaxMB)+" MB limit.", true)
	}
	if size > int64(request.MaxMB)<<20 {
		return failed(tooLarge, true)
	}
	name, err := filepath.Rel(request.OutDir, best)
	if err != nil {
		return failed("The download failed.", false)
	}
	return plugins.Result{Media: []plugins.Media{{Type: "video", File: name, Name: "video" + filepath.Ext(best)}}}
}

func videoDetails(ctx context.Context, request plugins.Request) plugins.Result {
	var out bytes.Buffer
	args := append(commonArgs(request), "--dump-single-json", "--skip-download", "--", request.URL)
	if err := tool(ctx, request, "yt-dlp", &out, args...); err != nil {
		return ytdlpFailure(request, err)
	}
	var details struct {
		Title       string `json:"title"`
		Description string `json:"description"`
		Uploader    string `json:"uploader"`
		UploadDate  string `json:"upload_date"`
	}
	if err := json.Unmarshal(out.Bytes(), &details); err != nil {
		return failed("The site's answer could not be read.", false)
	}
	result := plugins.Result{Title: details.Title, Text: details.Description, HasVideo: true}
	if d := details.UploadDate; len(d) == 8 && details.Uploader != "" {
		result.Text = strings.TrimSpace(details.Uploader + ", " + d[:4] + "-" + d[4:6] + "-" + d[6:] + "\n\n" + result.Text)
	}
	return result
}
