package api

import (
	"errors"
	"net/http"

	"keepit/internal/accounts"
)

type credentials struct {
	Name     string `json:"name"`
	Password string `json:"password"`
}

func (s *server) signIn(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	token, expires, err := s.Accounts.NewSession(user.ID)
	if err != nil {
		return err
	}
	s.setCookie(w, r, token, expires)
	return reply(w, http.StatusOK, user)
}

// enter reads a name and password, makes or checks the account and signs in.
func (s *server) enter(account func(r *http.Request, c credentials) (accounts.User, error)) http.HandlerFunc {
	return open(func(w http.ResponseWriter, r *http.Request) error {
		var c credentials
		if err := read(w, r, &c, maxBody); err != nil {
			return err
		}
		user, err := account(r, c)
		if err != nil {
			return err
		}
		return s.signIn(w, r, user)
	})
}

func (s *server) accountRoutes() {
	s.route("GET", "/status", open(s.status))
	s.route("POST", "/setup", s.enter(func(_ *http.Request, c credentials) (accounts.User, error) {
		return s.Accounts.Setup(c.Name, c.Password)
	}))
	s.route("POST", "/login", s.enter(func(r *http.Request, c credentials) (accounts.User, error) {
		return s.Accounts.Login(c.Name, c.Password, clientAddress(r))
	}))
	s.route("POST", "/logout", s.signed(s.logout))
	s.route("GET", "/invites/{code}", open(func(w http.ResponseWriter, r *http.Request) error {
		if err := s.Accounts.CheckInvite(r.PathValue("code")); err != nil {
			return err
		}
		return reply(w, http.StatusOK, nil)
	}))
	s.route("POST", "/invites/{code}", s.enter(func(r *http.Request, c credentials) (accounts.User, error) {
		return s.Accounts.AcceptInvite(r.PathValue("code"), c.Name, c.Password)
	}))
	s.route("GET", "/me", s.signed(s.me))
	s.route("POST", "/me/password", s.signed(s.password))
	s.route("POST", "/me/savekey", s.signed(func(w http.ResponseWriter, _ *http.Request, user accounts.User) error {
		key, err := s.Accounts.NewSaveKey(user.ID)
		if err != nil {
			return err
		}
		return reply(w, http.StatusOK, map[string]string{"saveKey": key})
	}))
	s.route("GET", "/me/tokens", s.signed(func(w http.ResponseWriter, _ *http.Request, user accounts.User) error {
		tokens, err := s.Accounts.Tokens(user.ID)
		if err != nil {
			return err
		}
		return reply(w, http.StatusOK, tokens)
	}))
	s.route("POST", "/me/tokens", s.signed(s.newToken))
	s.route("DELETE", "/me/tokens/{id}", s.signed(func(w http.ResponseWriter, r *http.Request, user accounts.User) error {
		if err := s.Accounts.DeleteToken(user.ID, r.PathValue("id")); err != nil {
			return err
		}
		return reply(w, http.StatusOK, nil)
	}))
}

func (s *server) status(w http.ResponseWriter, r *http.Request) error {
	needed, err := s.Accounts.SetupNeeded()
	if err != nil {
		return err
	}
	body := map[string]any{"setupNeeded": needed, "user": nil, "version": s.Version}
	user, _, err := s.user(r)
	switch {
	case err == nil:
		body["user"] = user
	case !errors.Is(err, errSignIn):
		return err
	}
	return reply(w, http.StatusOK, body)
}

func (s *server) logout(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	if c, err := r.Cookie(cookieName); err == nil {
		if err := s.Accounts.EndSession(c.Value); err != nil {
			return err
		}
		s.Events.Drop(user.ID)
	}
	s.setCookie(w, r, "", s.now())
	return reply(w, http.StatusOK, nil)
}

func (s *server) me(w http.ResponseWriter, _ *http.Request, user accounts.User) error {
	used, err := s.Store.Used(user.ID)
	if err != nil {
		return err
	}
	key, err := s.Accounts.SaveKey(user.ID)
	if err != nil {
		return err
	}
	return reply(w, http.StatusOK, map[string]any{"user": user, "storageUsed": used, "storageLimit": user.StorageLimit, "saveKey": key})
}

func (s *server) password(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	var body struct{ Old, New string }
	if err := read(w, r, &body, maxBody); err != nil {
		return err
	}
	session := ""
	if c, err := r.Cookie(cookieName); err == nil {
		session = c.Value
	}
	err := s.Accounts.ChangePassword(user, body.Old, body.New, session)
	if err != nil {
		return notSignedOut(err)
	}
	return reply(w, http.StatusOK, nil)
}

// notSignedOut avoids 401 for a wrong password of someone who is signed in.
func notSignedOut(err error) error {
	if errors.Is(err, accounts.ErrWrongPassword) {
		return apiError{http.StatusBadRequest, "wrong_password", "The current password is not right."}
	}
	return err
}

func (s *server) newToken(w http.ResponseWriter, r *http.Request, user accounts.User) error {
	var body struct{ Name string }
	if err := read(w, r, &body, maxBody); err != nil {
		return err
	}
	token, err := s.Accounts.NewToken(user.ID, body.Name)
	if err != nil {
		return err
	}
	return reply(w, http.StatusCreated, token)
}
