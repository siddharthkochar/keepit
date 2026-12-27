package media

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestProbeThumbnailAndFastStart(t *testing.T) {
	dir := t.TempDir()
	video := filepath.Join(dir, "v.mp4")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc=size=640x360:rate=10:duration=3",
		"-pix_fmt", "yuv420p", "-c:v", "libx264", video).CombinedOutput(); err != nil {
		t.Skip("ffmpeg cannot make a test video:", string(out))
	}
	if late, err := indexAtEnd(video); err != nil || !late {
		t.Fatal("expected the index at the end", late, err)
	}
	p, err := Prepare(context.Background(), video, "clip.MP4", "k")
	if err != nil {
		t.Fatal(err)
	}
	if late, _ := indexAtEnd(video); late {
		t.Error("index not moved")
	}
	if p.Type != "video" || p.Width != 640 || p.Height != 360 || p.Duration < 2.5 || !p.Thumb {
		t.Errorf("%+v", p.Media)
	}
	thumb, _ := Sniff(p.thumb)
	info, err := Probe(context.Background(), p.thumb, thumb)
	if err != nil || info.Width != 480 {
		t.Error("thumbnail", info, err)
	}
}

// A playlist named like a video must not make ffmpeg open anything else.
func TestPlaylistIsNotFollowed(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "video.mp4")
	os.WriteFile(fake, []byte("#EXTM3U\n#EXTINF:1,\nfile:///etc/passwd\n#EXT-X-ENDLIST\n"), 0o600)
	p, err := Prepare(context.Background(), fake, "video.mp4", "")
	if err != nil {
		t.Fatal(err)
	}
	if p.Type != "file" || p.Thumb || Inline(p.Mime) {
		t.Errorf("%+v", p.Media)
	}
}

func TestNameFollowsContent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x")
	os.WriteFile(path, []byte("<html><script>alert(1)</script>"), 0o600)
	p, err := Prepare(context.Background(), path, "photo.png", "")
	if err != nil {
		t.Fatal(err)
	}
	if p.Mime != "application/octet-stream" || Inline(p.Mime) {
		t.Errorf("%+v", p.Media)
	}
}
