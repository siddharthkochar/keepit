// Package app puts the server's pieces together.
package app

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"keepit/internal/accounts"
	"keepit/internal/api"
	"keepit/internal/events"
	"keepit/internal/guard"
	"keepit/internal/jobs"
	"keepit/internal/plugins"
	"keepit/internal/search"
	"keepit/internal/store"
	"keepit/internal/transfer"
	"keepit/internal/uploads"
	builtin "keepit/plugins"
)

type Config struct {
	Data      string // item folders, on the data drive
	Config    string // databases, settings, search files, tools
	PublicURL string
	Version   string
	// Self is this program, which also runs the built-in plugins.
	Self string
	// Guard is only set by tests; see guard.AllowForTest.
	Guard []guard.Option
}

type App struct {
	Handler http.Handler
	Jobs    *jobs.Manager
	Store   *store.Store
	Tools   *plugins.Tools

	db       *sql.DB
	accounts *accounts.Accounts
	plugins  plugins.Set
	proxy    *guard.Proxy
	events   *events.Hub
	uploads  *uploads.Uploads
	imports  *transfer.Importer
	search   *search.Index
	stop     context.CancelFunc
	ctx      context.Context
}

func New(c Config) (*App, error) {
	a := &App{}
	config, err := filepath.Abs(c.Config)
	if err != nil {
		return nil, err
	}
	data, err := filepath.Abs(c.Data)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(config, 0o700); err != nil {
		return nil, err
	}
	if a.db, err = store.OpenSQLite(filepath.Join(config, "app.db")); err != nil {
		return nil, err
	}
	users, err := accounts.New(a.db)
	if err != nil {
		return nil, err
	}
	fresh, err := users.SetupNeeded()
	if err != nil {
		return nil, err
	}
	searchDir := filepath.Join(config, "search")
	_, searchErr := os.Stat(searchDir)
	if a.Store, err = store.Open(data, config, fresh); err != nil {
		return nil, err
	}
	if a.search, err = search.Open(searchDir); err != nil {
		return nil, err
	}
	if a.proxy, err = guard.Start(guard.New(c.Guard...)); err != nil {
		return nil, err
	}
	a.Tools = plugins.OpenTools(filepath.Join(config, "tools"))
	set, problems := plugins.Load(builtin.Files, filepath.Join(config, "builtin"), filepath.Join(config, "plugins"))
	for _, problem := range problems {
		log.Println(problem)
	}
	a.accounts, a.plugins = users, set
	a.events = events.NewHub()
	a.uploads, err = uploads.New(a.db, a.Store, func(user string) (int64, error) {
		u, err := users.User(user)
		return u.StorageLimit, err
	})
	if err != nil {
		return nil, err
	}
	a.Jobs, err = jobs.New(jobs.Config{DB: a.db, Store: a.Store, Accounts: users, Uploads: a.uploads, Events: a.events, Plugins: set,
		Runner: plugins.Runner{Self: c.Self}, Tools: a.Tools, Proxy: a.proxy.URL, ClipDir: filepath.Join(config, "clips")})
	if err != nil {
		return nil, err
	}
	a.connect()
	if errors.Is(searchErr, fs.ErrNotExist) {
		if _, err := a.Store.Rescan(""); err != nil {
			return nil, err
		}
	}
	a.ctx, a.stop = context.WithCancel(context.Background())
	a.imports = transfer.New(a.Store, a.Jobs, a.uploads, a.events)
	a.Handler = api.New(api.Config{Store: a.Store, Accounts: users, Jobs: a.Jobs, Search: a.search, Uploads: a.uploads,
		Imports: a.imports, Events: a.events, Tools: a.Tools, Plugins: set, PublicURL: c.PublicURL, Version: c.Version, Stopping: a.ctx})
	return a, nil
}

// connect passes every change of an item on to search, the queue and open screens.
func (a *App) connect() {
	a.Store.PrivateTags = a.accounts.PrivateTags
	a.Store.Grants = a.accounts.Grants
	a.Store.OnSave = func(it *store.Item, content bool) {
		if content {
			files := make([]string, len(it.Media))
			for i, m := range it.Media {
				files[i] = m.Name
			}
			doc := search.Doc{ID: it.ID, Title: it.Title, Tags: it.Tags, Site: it.Site, Files: files, Text: it.Text}
			if err := a.search.Put(it.User, doc); err != nil {
				log.Println("search file:", err)
			}
			a.shareChanged(it.User, it.ID, it.State.Private)
		}
		a.events.Publish(it.User, "item", a.Jobs.View(it))
	}
	a.Store.OnDelete = func(user, id string) {
		if err := a.search.Remove(user, id); err != nil {
			log.Println("search file:", err)
		}
		a.Jobs.Forget(id)
		a.shareChanged(user, id, true)
		a.events.Publish(user, "removed", map[string]string{"id": id})
		a.events.Publish(user, "tags", struct{}{})
	}
}

// Start warms the search files, cleans up and begins working on the queue.
func (a *App) Start() error {
	if err := a.search.Warm(); err != nil {
		return err
	}
	all, err := a.Store.All("")
	if err != nil {
		return err
	}
	var users []string
	seen := map[string]bool{}
	for _, ref := range all {
		if !seen[ref.User] {
			seen[ref.User] = true
			users = append(users, ref.User)
		}
	}
	if err := a.uploads.Clean(users, true); err != nil {
		log.Println("clean up:", err)
	}
	if err := a.Jobs.Start(); err != nil {
		return err
	}
	go daily(a.ctx, 0, func() {
		if err := errors.Join(a.Store.Purge(time.Now()), a.uploads.Clean(nil, false)); err != nil {
			log.Println("clean up:", err)
		}
	})
	return nil
}

// UpdateDownloaders checks once a day for new versions of yt-dlp and gallery-dl.
func (a *App) UpdateDownloaders() {
	last, _ := a.Tools.Checked()
	wait := max(time.Until(last.Add(24*time.Hour)), time.Minute)
	go daily(a.ctx, wait, func() {
		if err := a.Tools.Update(a.ctx); err != nil {
			log.Println("downloader update:", err)
		}
	})
}

// daily runs work after wait and then every 24 hours.
func daily(ctx context.Context, wait time.Duration, work func()) {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			work()
			timer.Reset(24 * time.Hour)
		}
	}
}

// Disconnect ends the live streams, so that the web server can shut down.
func (a *App) Disconnect() { a.events.Close() }

// Close stops the queue and releases the databases.
func (a *App) Close() {
	a.stop()
	a.events.Close()
	a.imports.Close()
	a.Jobs.Stop()
	a.proxy.Close()
	a.Store.Close()
	a.db.Close()
}
