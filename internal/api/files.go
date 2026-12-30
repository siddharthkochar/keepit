package api

import (
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"strconv"
	"time"

	"keepit/internal/accounts"
	"keepit/internal/media"
	"keepit/internal/store"
	"keepit/internal/uploads"
)

func (s *server) fileRoutes() {
	for _, prefix := range []string{"", "/api/v1"} {
		s.mux.HandleFunc("GET "+prefix+"/media/{item}/{mid}", s.guarded("item", s.media))
		s.mux.HandleFunc("GET "+prefix+"/thumb/{item}/{mid}", s.guarded("item", s.thumb))
		s.mux.HandleFunc("GET "+prefix+"/shared/media/{item}/{mid}", s.signed(s.sharedMedia))
		s.mux.HandleFunc("GET "+prefix+"/shared/thumb/{item}/{mid}", s.signed(s.sharedThumb))
	}
	s.route("POST", "/uploads", s.signed(s.startUpload))
	s.route("GET", "/uploads/{id}", s.signed(s.uploadStatus))
	s.route("PUT", "/uploads/{id}", s.signed(s.uploadPiece))
}

func (s *server) find(r *http.Request, user string) (*store.Item, store.Media, error) {
	it, err := s.Store.Get(user, r.PathValue("item"))
	if err != nil {
		return nil, store.Media{}, err
	}
	m, ok := it.FindMedia(r.PathValue("mid"))
	if !ok {
		return nil, m, errNoMedia
	}
	return it, m, nil
}

// serve sends a file with range support.
func serve(w http.ResponseWriter, r *http.Request, path string) error {
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return errNoMedia
	}
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	http.ServeContent(w, r, "", info.ModTime(), file)
	return nil
}

func (s *server) media(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	it, m, err := s.find(r, user.ID)
	if err != nil {
		return err
	}
	return sendMedia(w, r, it, m, s.keep(it, "private, max-age=86400"))
}

// sendMedia sends an attached file. Only known pictures, video and audio are
// shown in the browser, and even those are sandboxed.
func sendMedia(w http.ResponseWriter, r *http.Request, it *store.Item, m store.Media, cache string) error {
	header := w.Header()
	contentType, disposition := m.Mime, "inline"
	if !media.Inline(m.Mime) {
		contentType, disposition = "application/octet-stream", "attachment"
	}
	if r.URL.Query().Get("download") == "1" {
		disposition = "attachment"
	}
	header.Set("Content-Type", contentType)
	header.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": m.Name}))
	header.Set("Content-Security-Policy", "sandbox")
	header.Set("Cache-Control", cache)
	return serve(w, r, store.MediaPath(it, m))
}

func (s *server) thumb(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	it, m, err := s.find(r, user.ID)
	if err != nil {
		return err
	}
	return sendThumb(w, r, it, m, s.keep(it, "private, max-age=31536000, immutable"))
}

func sendThumb(w http.ResponseWriter, r *http.Request, it *store.Item, m store.Media, cache string) error {
	if !m.Thumb {
		return errNoMedia
	}
	path := store.ThumbPath(it, m.ID)
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		// thumbnails can be rebuilt
		kind, err := media.Sniff(store.MediaPath(it, m))
		if err != nil {
			return errNoMedia
		}
		if err := media.Thumbnail(r.Context(), store.MediaPath(it, m), kind, m.Duration, path); err != nil {
			return errNoMedia
		}
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", cache)
	return serve(w, r, path)
}

// keep is the caching rule of a file; a hidden one leaves no copy in the browser.
func (s *server) keep(it *store.Item, rule string) string {
	if s.Store.IsHidden(it.User, it.State.Private, it.Tags) {
		return "no-store"
	}
	return rule
}

func (s *server) startUpload(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	var body struct {
		ItemID string `json:"itemId"`
		Name   string `json:"name"`
		Size   int64  `json:"size"`
	}
	if err := read(w, r, &body, maxBody); err != nil {
		return err
	}
	if err := s.allowed(r, user.ID, body.ItemID); err != nil {
		return err
	}
	up, err := s.Uploads.Create(user.ID, body.ItemID, body.Name, body.Size)
	if err != nil {
		return err
	}
	return reply(w, http.StatusCreated, map[string]any{"id": up.ID, "chunkSize": uploads.ChunkSize})
}

func (s *server) uploadStatus(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	_, offset, err := s.Uploads.Get(user.ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	return reply(w, http.StatusOK, map[string]any{"offset": offset})
}

func (s *server) uploadPiece(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	offset, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if err != nil || offset < 0 {
		return errBadInput
	}
	// a slow phone connection must not be cut off by the server's read timeout
	if err := http.NewResponseController(w).SetReadDeadline(time.Now().Add(time.Hour)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	var body io.Reader = http.MaxBytesReader(w, r.Body, uploads.ChunkSize)
	have, it, err := s.Uploads.Write(r.Context(), user.ID, r.PathValue("id"), offset, body)
	var wrong uploads.OffsetError
	if errors.As(err, &wrong) {
		fail(w, apiError{http.StatusConflict, "wrong_offset", wrong.Error()}, map[string]any{"offset": wrong.Offset})
		return nil
	}
	if err != nil {
		return err
	}
	answer := map[string]any{"offset": have}
	if it != nil {
		if err := s.Jobs.Retag(user.ID, it.ID); err != nil {
			return err
		}
		answer["item"] = s.shown(it, s.unlocked(r, user.ID))
	}
	return reply(w, http.StatusOK, answer)
}
