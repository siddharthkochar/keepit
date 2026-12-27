// Package media identifies files and makes thumbnails with ffmpeg.
package media

import (
	"bytes"
	"io"
	"os"
)

// Kind is what a file's first bytes say it is; names and claimed types are not trusted.
type Kind struct {
	Type   string // image, video or file (audio counts as file)
	Mime   string
	Ext    string
	format string // ffmpeg input format, "" if ffmpeg is not used on it
}

var unknown = Kind{Type: "file", Mime: "application/octet-stream"}

// Inline reports whether a browser may show the type directly; everything else is downloaded.
func Inline(mime string) bool {
	switch mime {
	case "image/jpeg", "image/png", "image/gif", "image/webp", "image/avif",
		"video/mp4", "video/webm", "video/quicktime",
		"audio/mpeg", "audio/mp4", "audio/ogg", "audio/wav", "audio/flac":
		return true
	}
	return false
}

// Sniff reads the start of a file.
func Sniff(path string) (Kind, error) {
	file, err := os.Open(path)
	if err != nil {
		return unknown, err
	}
	defer file.Close()
	head := make([]byte, 64)
	n, err := io.ReadFull(file, head)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return unknown, err
	}
	return detect(head[:n]), nil
}

func detect(head []byte) Kind {
	has := func(offset int, sign string) bool {
		return len(head) >= offset+len(sign) && string(head[offset:offset+len(sign)]) == sign
	}
	switch {
	case has(0, "\xff\xd8\xff"):
		return Kind{"image", "image/jpeg", ".jpg", "jpeg_pipe"}
	case has(0, "\x89PNG\r\n\x1a\n"):
		return Kind{"image", "image/png", ".png", "png_pipe"}
	case has(0, "GIF87a"), has(0, "GIF89a"):
		return Kind{"image", "image/gif", ".gif", "gif"}
	case has(0, "RIFF") && has(8, "WEBP"):
		return Kind{"image", "image/webp", ".webp", "webp_pipe"}
	case has(4, "ftyp"):
		switch {
		case has(8, "avif"), has(8, "avis"):
			return Kind{"image", "image/avif", ".avif", "mov"}
		case has(8, "heic"), has(8, "heix"), has(8, "mif1"):
			return Kind{"file", "image/heic", ".heic", ""}
		case has(8, "M4A "), has(8, "M4B "):
			return Kind{"file", "audio/mp4", ".m4a", "mov"}
		case has(8, "qt  "):
			return Kind{"video", "video/quicktime", ".mov", "mov"}
		}
		return Kind{"video", "video/mp4", ".mp4", "mov"}
	case has(0, "\x1a\x45\xdf\xa3"):
		if bytes.Contains(head, []byte("webm")) {
			return Kind{"video", "video/webm", ".webm", "matroska"}
		}
		return Kind{"video", "video/x-matroska", ".mkv", "matroska"}
	case has(0, "ID3"), has(0, "\xff\xfb"), has(0, "\xff\xf3"):
		return Kind{"file", "audio/mpeg", ".mp3", "mp3"}
	case has(0, "OggS"):
		return Kind{"file", "audio/ogg", ".ogg", "ogg"}
	case has(0, "RIFF") && has(8, "WAVE"):
		return Kind{"file", "audio/wav", ".wav", "wav"}
	case has(0, "fLaC"):
		return Kind{"file", "audio/flac", ".flac", "flac"}
	case has(0, "%PDF-"):
		return Kind{"file", "application/pdf", ".pdf", ""}
	}
	return unknown
}
