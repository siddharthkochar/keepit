package api

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"keepit/internal/accounts"
	"keepit/internal/media"
	"keepit/internal/plugins"
)

func (s *server) adminRoutes() {
	s.route("GET", "/settings", s.admin(s.settings))
	s.route("PATCH", "/settings", s.admin(s.changeSettings))
	s.route("GET", "/users", s.admin(s.users))
	s.route("PATCH", "/users/{id}", s.admin(s.changeUser))
	s.route("POST", "/invites", s.admin(s.invite))
	s.route("GET", "/plugins", s.admin(s.plugins))
	s.route("POST", "/plugins/update", s.admin(s.update))
	s.route("POST", "/rescan", s.admin(func(w http.ResponseWriter, _ *http.Request, _ accounts.User) error {
		count, err := s.Store.RescanWith("", media.Describe)
		if err != nil {
			return err
		}
		return reply(w, http.StatusOK, map[string]int{"items": count})
	}))
}

func (s *server) publicURL() (string, error) {
	settings, err := s.Accounts.Settings()
	if settings.PublicURL != "" {
		return strings.TrimRight(settings.PublicURL, "/"), err
	}
	return strings.TrimRight(s.PublicURL, "/"), err
}

func (s *server) answerSettings(w http.ResponseWriter) error {
	settings, err := s.Accounts.Settings()
	if err != nil {
		return err
	}
	settings.Tagger.Key = "" // never sent back
	if settings.PublicURL == "" {
		settings.PublicURL = s.PublicURL
	}
	return reply(w, http.StatusOK, settings)
}

func (s *server) settings(w http.ResponseWriter, _ *http.Request, _ accounts.User) error {
	return s.answerSettings(w)
}

func webAddress(address string) bool {
	if address == "" {
		return true
	}
	u, err := url.Parse(address)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func badSetting(message string) error { return apiError{http.StatusBadRequest, "bad_setting", message} }

func set[T any](target *T, value *T) {
	if value != nil {
		*target = *value
	}
}

func (s *server) changeSettings(w http.ResponseWriter, r *http.Request, _ accounts.User) error {
	var body struct {
		Tagger *struct {
			Provider *string `json:"provider"`
			BaseURL  *string `json:"baseUrl"`
			Model    *string `json:"model"`
			Key      *string `json:"key"`
		} `json:"tagger"`
		Video *struct {
			MaxHeight *int `json:"maxHeight"`
			MaxMB     *int `json:"maxMB"`
		} `json:"video"`
		Workers *struct {
			Video *int `json:"video"`
			Other *int `json:"other"`
		} `json:"workers"`
		PublicURL *string `json:"publicUrl"`
	}
	if err := read(w, r, &body, maxBody); err != nil {
		return err
	}
	settings, err := s.Accounts.Settings()
	if err != nil {
		return err
	}
	if t := body.Tagger; t != nil {
		set(&settings.Tagger.Provider, t.Provider)
		set(&settings.Tagger.BaseURL, t.BaseURL)
		set(&settings.Tagger.Model, t.Model)
		set(&settings.Tagger.Key, t.Key)
	}
	if v := body.Video; v != nil {
		set(&settings.Video.MaxHeight, v.MaxHeight)
		set(&settings.Video.MaxMB, v.MaxMB)
	}
	if n := body.Workers; n != nil {
		set(&settings.Workers.Video, n.Video)
		set(&settings.Workers.Other, n.Other)
	}
	set(&settings.PublicURL, body.PublicURL)
	switch {
	case !slices.Contains([]string{"off", "gemini", "openai"}, settings.Tagger.Provider):
		return badSetting("Choose off, gemini or openai.")
	case !webAddress(settings.Tagger.BaseURL) || !webAddress(settings.PublicURL):
		return badSetting("Addresses must start with http:// or https://.")
	case settings.Video.MaxHeight < 144 || settings.Video.MaxHeight > 4320:
		return badSetting("The video height must be between 144 and 4320.")
	case settings.Video.MaxMB < 1 || settings.Video.MaxMB > 100_000:
		return badSetting("The video size limit must be between 1 and 100000 MB.")
	case settings.Workers.Video < 1 || settings.Workers.Video > 8 || settings.Workers.Other < 1 || settings.Workers.Other > 8:
		return badSetting("Workers must be between 1 and 8.")
	}
	if err := s.Accounts.SetValue("settings", settings); err != nil {
		return err
	}
	s.Jobs.Wake()
	return s.answerSettings(w)
}

type person struct {
	accounts.User
	Disabled     bool  `json:"disabled"`
	StorageLimit int64 `json:"storageLimit"`
	StorageUsed  int64 `json:"storageUsed"`
}

func (s *server) person(u accounts.User) (person, error) {
	used, err := s.Store.Used(u.ID)
	return person{User: u, Disabled: u.Disabled, StorageLimit: u.StorageLimit, StorageUsed: used}, err
}

func (s *server) users(w http.ResponseWriter, _ *http.Request, _ accounts.User) error {
	users, err := s.Accounts.Users()
	if err != nil {
		return err
	}
	out := make([]person, len(users))
	for i, u := range users {
		if out[i], err = s.person(u); err != nil {
			return err
		}
	}
	return reply(w, http.StatusOK, out)
}

func (s *server) changeUser(w http.ResponseWriter, r *http.Request, admin accounts.User) error {
	var body struct {
		StorageLimit *int64 `json:"storageLimit"`
		Disabled     *bool  `json:"disabled"`
	}
	if err := read(w, r, &body, maxBody); err != nil {
		return err
	}
	id := r.PathValue("id")
	if id == admin.ID && body.Disabled != nil && *body.Disabled {
		return badSetting("You cannot turn off your own account.")
	}
	u, err := s.Accounts.UpdateUser(id, body.StorageLimit, body.Disabled)
	if err != nil {
		return err
	}
	if u.Disabled {
		s.Events.Drop(u.ID)
	}
	if body.Disabled != nil {
		s.sharesChanged(u.ID, nil)
	}
	out, err := s.person(u)
	if err != nil {
		return err
	}
	return reply(w, http.StatusOK, out)
}

func (s *server) invite(w http.ResponseWriter, _ *http.Request, _ accounts.User) error {
	code, expires, err := s.Accounts.NewInvite()
	if err != nil {
		return err
	}
	base, err := s.publicURL()
	if err != nil {
		return err
	}
	return reply(w, http.StatusCreated, map[string]any{"code": code, "url": base + "/#/invite/" + code, "expires": expires})
}

type pluginInfo struct {
	Name      string     `json:"name"`
	Version   string     `json:"version"`
	LastCheck *time.Time `json:"lastCheck,omitempty"`
	Error     string     `json:"error,omitempty"`
}

func (s *server) pluginList(ctx context.Context) []pluginInfo {
	var out []pluginInfo
	checked, problem := s.Tools.Checked()
	for _, name := range []string{"yt-dlp", "gallery-dl"} {
		info := pluginInfo{Name: name, Error: problem}
		if !checked.IsZero() {
			info.LastCheck = &checked
		}
		version, err := plugins.Version(ctx, s.Tools.Path(name))
		if err != nil {
			version, info.Error = "not working", "The program does not start."
		}
		info.Version = version
		out = append(out, info)
	}
	for _, m := range s.Plugins {
		out = append(out, pluginInfo{Name: m.Name, Version: m.Version})
	}
	return out
}

func (s *server) plugins(w http.ResponseWriter, r *http.Request, _ accounts.User) error {
	return reply(w, http.StatusOK, s.pluginList(r.Context()))
}

func (s *server) update(w http.ResponseWriter, r *http.Request, _ accounts.User) error {
	// an install must not be cut off half way when the page is closed
	if err := s.Tools.Update(context.WithoutCancel(r.Context())); err != nil {
		return apiError{http.StatusBadGateway, "update_failed", "The update did not work; the previous version is kept."}
	}
	return s.plugins(w, r, accounts.User{})
}
