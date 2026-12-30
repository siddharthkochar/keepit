package api

import (
	"errors"
	"net/http"

	"keepit/internal/accounts"
)

// The page sent by the "Save to KeepIt" bookmark may be at most this large.
const maxClip = 20 << 20

// clip takes the page as the user's browser shows it. The key in the body is the
// only credential, and it can do nothing but this.
func (s *server) clip(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Key   string `json:"key"`
		URL   string `json:"url"`
		Title string `json:"title"`
		HTML  string `json:"html"`
	}
	if err := read(w, r, &body, maxClip); err != nil {
		return err
	}
	user, err := s.Accounts.SaveKeyUser(body.Key)
	if errors.Is(err, accounts.ErrNotFound) || body.Key == "" {
		return apiError{http.StatusUnauthorized, "bad_key", "This Save to KeepIt button does not work any more."}
	}
	if err != nil {
		return err
	}
	it, existing, err := s.Jobs.Clip(user.ID, body.URL, body.Title, body.HTML)
	if err != nil {
		return err
	}
	return s.saved(w, it, existing, false)
}
