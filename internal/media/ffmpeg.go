package media

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// Two at a time: thumbnails must not starve the rest of a small computer.
var slots = make(chan struct{}, 2)

var errNotUsable = errors.New("this file type has no preview")

// input makes ffmpeg read exactly one local file in the detected format. A file
// that merely claims to be a video (a playlist, say) can then not make ffmpeg
// open addresses or other files.
func input(kind Kind, path string) ([]string, error) {
	if kind.format == "" {
		return nil, errNotUsable
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	return []string{"-protocol_whitelist", "file", "-f", kind.format, "-i", "file:" + absolute}, nil
}

func run(ctx context.Context, program string, args ...string) ([]byte, error) {
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	return cmd.Output()
}

type Info struct {
	Width, Height int
	Duration      float64
}

// Probe reads size and length.
func Probe(ctx context.Context, path string, kind Kind) (Info, error) {
	var info Info
	source, err := input(kind, path)
	if err != nil {
		return info, err
	}
	args := append([]string{"-v", "error", "-print_format", "json", "-show_entries", "stream=codec_type,width,height:format=duration"}, source...)
	out, err := run(ctx, "ffprobe", args...)
	if err != nil {
		return info, err
	}
	var parsed struct {
		Streams []struct {
			Type   string `json:"codec_type"`
			Width  int    `json:"width"`
			Height int    `json:"height"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil {
		return info, err
	}
	for _, s := range parsed.Streams {
		if s.Type == "video" && info.Width == 0 {
			info.Width, info.Height = s.Width, s.Height
		}
	}
	if kind.Type != "image" {
		info.Duration, _ = strconv.ParseFloat(parsed.Format.Duration, 64)
	}
	return info, nil
}

// Thumbnail writes a JPEG at most 480 pixels wide.
func Thumbnail(ctx context.Context, path string, kind Kind, duration float64, target string) error {
	if kind.Type != "image" && kind.Type != "video" {
		return errNotUsable
	}
	source, err := input(kind, path)
	if err != nil {
		return err
	}
	args := []string{"-nostdin", "-v", "error", "-y"}
	if kind.Type == "video" && duration > 2 {
		args = append(args, "-ss", "1")
	}
	args = append(args, source...)
	args = append(args, "-map", "0:v:0", "-frames:v", "1", "-vf", "scale='min(480,iw)':-2", "-q:v", "5", "-f", "mjpeg")
	temporary := target + ".part"
	defer os.Remove(temporary)
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	if _, err := run(ctx, "ffmpeg", append(args, "file:"+temporary)...); err != nil {
		return err
	}
	if info, err := os.Stat(temporary); err != nil || info.Size() == 0 {
		return errNotUsable
	}
	return os.Rename(temporary, target)
}

// indexAtEnd reports whether an MP4 has its index behind the data, which makes a
// browser read the whole file before it can play.
func indexAtEnd(path string) (bool, error) {
	file, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer file.Close()
	var header [16]byte
	for offset := int64(0); ; {
		if _, err := file.ReadAt(header[:8], offset); err != nil {
			if errors.Is(err, io.EOF) {
				return false, nil
			}
			return false, err
		}
		size := int64(binary.BigEndian.Uint32(header[:4]))
		switch string(header[4:8]) {
		case "moov":
			return false, nil
		case "mdat":
			return true, nil
		}
		if size == 1 {
			if _, err := file.ReadAt(header[8:16], offset+8); err != nil {
				return false, err
			}
			size = int64(binary.BigEndian.Uint64(header[8:16]))
		}
		if size < 8 {
			return false, nil
		}
		offset += size
	}
}

// FastStart moves the index of a downloaded MP4 to the front, without re-encoding.
func FastStart(ctx context.Context, path string, kind Kind) error {
	if kind.Mime != "video/mp4" {
		return nil
	}
	late, err := indexAtEnd(path)
	if err != nil || !late {
		return err
	}
	source, err := input(kind, path)
	if err != nil {
		return err
	}
	temporary := path + ".faststart.mp4"
	defer os.Remove(temporary)
	args := append([]string{"-nostdin", "-v", "error", "-y"}, source...)
	args = append(args, "-map", "0:v?", "-map", "0:a?", "-c", "copy", "-movflags", "+faststart", "-f", "mp4", "file:"+temporary)
	if _, err := run(ctx, "ffmpeg", args...); err != nil {
		return err
	}
	return os.Rename(temporary, path)
}
