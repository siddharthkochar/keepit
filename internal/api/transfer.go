package api

import (
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"time"

	"keepit/internal/accounts"
	"keepit/internal/transfer"
	"keepit/internal/uploads"
)

// The largest file for an import when the account has no storage limit.
const maxImport = 16 << 30

func (s *server) transferRoutes() {
	s.route("POST", "/import", s.signed(s.startImport))
	s.route("GET", "/import", s.signed(func(w http.ResponseWriter, r *http.Request, user accounts.User) error {
		return reply(w, http.StatusOK, s.Imports.Status(user.ID, s.unlocked(r, user.ID)))
	}))
	s.route("GET", "/export", s.signed(s.export))
}

// patient keeps a long upload alive for as long as data keeps arriving.
type patient struct {
	source  io.Reader
	control *http.ResponseController
	renewed time.Time
}

func (p *patient) Read(b []byte) (int, error) {
	if time.Since(p.renewed) > time.Minute {
		p.renewed = time.Now()
		// a slow phone connection must not be cut off by the server's read timeout
		if err := p.control.SetReadDeadline(p.renewed.Add(time.Hour)); err != nil && !errors.Is(err, http.ErrNotSupported) {
			return 0, err
		}
	}
	return p.source.Read(b)
}

// startImport takes the file as the body of the request and imports it in the background.
func (s *server) startImport(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	room, err := s.Uploads.Room(user.ID)
	if err != nil {
		return err
	}
	if r.ContentLength > room || room <= 0 {
		return uploads.ErrFull
	}
	job, err := s.Imports.Begin(user.ID)
	if errors.Is(err, transfer.ErrBusy) {
		return apiError{http.StatusConflict, "busy", err.Error()}
	}
	if err != nil {
		return err
	}
	if err := receive(w, r, job.File(), min(room, maxImport)); err != nil {
		job.Abort()
		return err
	}
	var bad transfer.BadFile
	err = job.Start(r.URL.Query().Get("video") == "1")
	if errors.As(err, &bad) {
		return apiError{http.StatusBadRequest, "bad_file", bad.Error()}
	}
	if err != nil {
		return err
	}
	return reply(w, http.StatusAccepted, s.Imports.Status(user.ID, s.unlocked(r, user.ID)))
}

func receive(w http.ResponseWriter, r *http.Request, target string, limit int64) error {
	file, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	body := &patient{source: http.MaxBytesReader(w, r.Body, limit), control: http.NewResponseController(w)}
	_, err = io.Copy(file, body)
	err = errors.Join(err, file.Close())
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) && limit < maxImport {
		return uploads.ErrFull
	}
	return err
}

// export streams the zip. Once it has started, a failure breaks the connection,
// so that a cut-off file never looks complete.
func (s *server) export(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	if err := s.Store.Check(); err != nil {
		return err
	}
	refs, err := s.Store.All(user.ID)
	if err != nil {
		return err
	}
	name := "keepit-export-" + s.now().Format("2006-01-02") + ".zip"
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("Cache-Control", "no-store")
	if err := transfer.Export(w, s.Store, refs, s.unlocked(r, user.ID)); err != nil {
		log.Println("export:", err)
		panic(http.ErrAbortHandler)
	}
	return nil
}
