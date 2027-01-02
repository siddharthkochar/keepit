// Package api is the HTTP interface described in docs/api.md.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"mime"
	"net"
	"net/http"
	"strings"
	"time"

	"keepit/internal/accounts"
	"keepit/internal/events"
	"keepit/internal/jobs"
	"keepit/internal/plugins"
	"keepit/internal/search"
	"keepit/internal/store"
	"keepit/internal/transfer"
	"keepit/internal/uploads"
)

type Config struct {
	Store     *store.Store
	Accounts  *accounts.Accounts
	Jobs      *jobs.Manager
	Search    *search.Index
	Uploads   *uploads.Uploads
	Imports   *transfer.Importer
	Events    *events.Hub
	Tools     *plugins.Tools
	Plugins   plugins.Set
	PublicURL string
	Version   string
	// Stopping ends when the server shuts down.
	Stopping context.Context
}

type server struct {
	Config
	mux *http.ServeMux
}

const cookieName = "keepit_session"

type handler func(w http.ResponseWriter, r *http.Request, user accounts.User) error

// apiError is an error with its HTTP status and code.
type apiError struct {
	status  int
	code    string
	message string
}

func (e apiError) Error() string { return e.message }

var (
	errSignIn    = apiError{http.StatusUnauthorized, "not_signed_in", "Please sign in."}
	errForbidden = apiError{http.StatusForbidden, "forbidden", "Only the administrator can do this."}
	errHeader    = apiError{http.StatusForbidden, "missing_header", "This request did not come from KeepIt."}
	errBadInput  = apiError{http.StatusBadRequest, "bad_request", "The request could not be understood."}
)

func New(c Config) http.Handler {
	s := &server{Config: c, mux: http.NewServeMux()}
	s.accountRoutes()
	s.itemRoutes()
	s.fileRoutes()
	s.privateRoutes()
	s.shareRoutes()
	s.sharedRoutes()
	s.adminRoutes()
	s.transferRoutes()
	s.mux.HandleFunc("GET /healthz", s.health)
	s.webRoutes()
	return s
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "same-origin")
	s.mux.ServeHTTP(w, r)
}

// route registers an API path, under /api/v1.
func (s *server) route(method, path string, h http.HandlerFunc) {
	s.mux.HandleFunc(method+" /api/v1"+path, h)
}

// user finds who is asking. cookie is true when the login cookie was used.
func (s *server) user(r *http.Request) (user accounts.User, cookie bool, err error) {
	if token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		user, err = s.Accounts.TokenUser(token)
	} else if c, cookieErr := r.Cookie(cookieName); cookieErr == nil {
		user, err = s.Accounts.SessionUser(c.Value)
		cookie = true
	} else {
		err = errSignIn
	}
	if errors.Is(err, accounts.ErrNotFound) {
		err = errSignIn
	}
	return user, cookie, err
}

// signed wraps a handler that needs a signed-in user. A request that changes
// something and uses the cookie must carry X-KeepIt, which other sites cannot send.
func (s *server) signed(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, cookie, err := s.user(r)
		if err == nil && cookie && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("X-KeepIt") != "1" {
			err = errHeader
		}
		if err == nil {
			err = h(w, r, user)
		}
		if err != nil {
			fail(w, err, nil)
		}
	}
}

func (s *server) admin(h handler) http.HandlerFunc {
	return s.signed(func(w http.ResponseWriter, r *http.Request, user accounts.User) error {
		if !user.Admin {
			return errForbidden
		}
		return h(w, r, user)
	})
}

// open wraps a handler that needs no sign-in.
func open(h func(w http.ResponseWriter, r *http.Request) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			fail(w, err, nil)
		}
	}
}

func reply(w http.ResponseWriter, status int, body any) error {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if body == nil {
		body = struct{}{}
	}
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.Println("reply:", err)
	}
	return nil
}

var errorCodes = []struct {
	err    error
	status int
	code   string
}{
	{store.ErrNotFound, http.StatusNotFound, "not_found"},
	{store.ErrStale, http.StatusConflict, "stale_version"},
	{store.ErrNotTrashed, http.StatusConflict, "not_in_trash"},
	{store.ErrBadURL, http.StatusBadRequest, "bad_url"},
	{store.ErrBadTag, http.StatusBadRequest, "bad_tag"},
	{store.ErrHidden, http.StatusConflict, "private"},
	{store.ErrNoDrive, http.StatusServiceUnavailable, "no_drive"},
	{jobs.ErrNoAddress, http.StatusBadRequest, "no_address"},
	{accounts.ErrWrongPassword, http.StatusUnauthorized, "wrong_password"},
	{accounts.ErrTooMany, http.StatusTooManyRequests, "too_many_attempts"},
	{accounts.ErrWrongPin, http.StatusBadRequest, "wrong_pin"},
	{accounts.ErrBadPin, http.StatusBadRequest, "bad_pin"},
	{accounts.ErrNoPin, http.StatusConflict, "no_pin"},
	{accounts.ErrNameTaken, http.StatusConflict, "name_taken"},
	{accounts.ErrBadName, http.StatusBadRequest, "bad_name"},
	{accounts.ErrBadPassword, http.StatusBadRequest, "bad_password"},
	{accounts.ErrSetupDone, http.StatusConflict, "setup_done"},
	{accounts.ErrBadInvite, http.StatusNotFound, "bad_invite"},
	{accounts.ErrNotFound, http.StatusNotFound, "not_found"},
	{uploads.ErrNotFound, http.StatusNotFound, "not_found"},
	{uploads.ErrFull, http.StatusRequestEntityTooLarge, "storage_full"},
	{uploads.ErrTooLong, http.StatusRequestEntityTooLarge, "too_long"},
	{uploads.ErrBadSize, http.StatusBadRequest, "bad_size"},
}

// fail writes the error answer; extra adds top level fields next to "error".
func fail(w http.ResponseWriter, err error, extra map[string]any) {
	var e apiError
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &e):
	case errors.As(err, &tooLarge):
		e = apiError{http.StatusRequestEntityTooLarge, "too_large", "This is too big."}
	default:
		e = apiError{http.StatusInternalServerError, "server_error", "Something went wrong on the server."}
		known := false
		for _, k := range errorCodes {
			if errors.Is(err, k.err) {
				e, known = apiError{k.status, k.code, k.err.Error()}, true
				break
			}
		}
		if !known {
			log.Println("request failed:", err)
		}
	}
	body := map[string]any{"error": map[string]string{"code": e.code, "message": e.message}}
	for name, value := range extra {
		body[name] = value
	}
	reply(w, e.status, body)
}

const maxBody = 2 << 20

// read decodes a JSON body. Requiring the content type also stops other sites
// from posting here with a plain form.
func read(w http.ResponseWriter, r *http.Request, out any, limit int64) error {
	contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if contentType != "application/json" {
		return apiError{http.StatusUnsupportedMediaType, "bad_request", "Send JSON (Content-Type: application/json)."}
	}
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(out)
	var tooLarge *http.MaxBytesError
	if err != nil && !errors.As(err, &tooLarge) {
		return errBadInput
	}
	return err
}

func (s *server) secure(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" || strings.HasPrefix(s.PublicURL, "https://")
}

func (s *server) setCookie(w http.ResponseWriter, r *http.Request, value string, expires time.Time) {
	c := &http.Cookie{Name: cookieName, Value: value, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: s.secure(r), Expires: expires}
	if value == "" {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}

func clientAddress(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *server) health(w http.ResponseWriter, _ *http.Request) {
	err := s.Store.Check()
	if err == nil {
		_, err = s.Accounts.SetupNeeded()
	}
	if err != nil {
		log.Println("health:", err)
		http.Error(w, "not ready", http.StatusServiceUnavailable)
		return
	}
	w.Write([]byte("ok\n"))
}
