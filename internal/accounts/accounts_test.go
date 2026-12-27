package accounts

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"keepit/internal/store"
)

func open(t *testing.T) *Accounts {
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	a, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestFirstAccountInvitesAndTokens(t *testing.T) {
	a := open(t)
	admin, err := a.Setup("Ann", "password one")
	if err != nil || !admin.Admin {
		t.Fatal(admin, err)
	}
	if _, err := a.Setup("Eve", "password two"); !errors.Is(err, ErrSetupDone) {
		t.Fatal("second setup:", err)
	}
	code, _, err := a.NewInvite()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.AcceptInvite(code, "ann", "password two"); !errors.Is(err, ErrNameTaken) {
		t.Fatal("same name:", err)
	}
	bob, err := a.AcceptInvite(code, "Bob", "password two")
	if err != nil || bob.Admin {
		t.Fatal(bob, err)
	}
	if _, err := a.AcceptInvite(code, "Cat", "password three"); !errors.Is(err, ErrBadInvite) {
		t.Fatal("invite used twice:", err)
	}
	token, err := a.NewToken(bob.ID, "phone")
	if err != nil {
		t.Fatal(err)
	}
	var stored string
	a.db.QueryRow("SELECT hash FROM tokens").Scan(&stored)
	if stored == token.Token || strings.Contains(stored, token.Token) {
		t.Error("token stored as it is")
	}
	if u, err := a.TokenUser(token.Token); err != nil || u.ID != bob.ID {
		t.Fatal(u, err)
	}
	if err := a.DeleteToken(admin.ID, token.ID); !errors.Is(err, ErrNotFound) {
		t.Error("another user deleted the token:", err)
	}
	if list, _ := a.Tokens(admin.ID); len(list) != 0 {
		t.Error("another user's tokens listed", list)
	}
	var hash string
	a.db.QueryRow("SELECT hash FROM users WHERE name = 'Ann'").Scan(&hash)
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Error("hash", hash)
	}
}

func TestLoginLimitAndDisabled(t *testing.T) {
	a := open(t)
	a.Setup("Ann", "password one")
	u, err := a.Login("ann", "password one", "1")
	if err != nil {
		t.Fatal(err)
	}
	session, _, _ := a.NewSession(u.ID)
	if _, err := a.SessionUser(session); err != nil {
		t.Fatal(err)
	}
	yes := true
	a.UpdateUser(u.ID, nil, &yes)
	if _, err := a.SessionUser(session); err == nil {
		t.Error("disabled user still logged in")
	}
	if _, err := a.Login("ann", "password one", "1"); !errors.Is(err, ErrWrongPassword) {
		t.Error("disabled user can log in", err)
	}
	for i := 0; i < 12; i++ {
		_, err = a.Login("zed", "wrong password", "2")
	}
	if !errors.Is(err, ErrTooMany) {
		t.Error("no limit:", err)
	}
}
