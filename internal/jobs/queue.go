// Package jobs saves what a link points to: a queue in SQLite that survives a
// restart, with retries and live progress.
package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"keepit/internal/accounts"
	"keepit/internal/events"
	"keepit/internal/plugins"
	"keepit/internal/store"
	"keepit/internal/uploads"
)

// Parts of an item that are saved one by one.
const (
	Text   = "text"
	Images = "images"
	Video  = "video"
	Tags   = "tags"
)

const (
	waiting     = "waiting"
	running     = "running"
	maxAttempts = 3 // the first try and two more
)

const schema = `CREATE TABLE IF NOT EXISTS jobs(id INTEGER PRIMARY KEY AUTOINCREMENT, user TEXT NOT NULL, item TEXT NOT NULL,
 part TEXT NOT NULL, state TEXT NOT NULL, attempts INTEGER NOT NULL DEFAULT 0, runAfter INTEGER NOT NULL, payload TEXT NOT NULL,
 UNIQUE(item, part, state));`

// Payload is what a job needs beyond the item itself.
type Payload struct {
	// Want lists the parts asked for, so that a text job knows what to queue next.
	Want []string `json:"want,omitempty"`
	// Clip is the file with the HTML sent by the browser; Title is the page title it saw.
	Clip  string          `json:"clip,omitempty"`
	Title string          `json:"title,omitempty"`
	Media []plugins.Media `json:"media,omitempty"`
	// Keep: the text was already saved well, so only missing fields are filled.
	Keep bool `json:"keep,omitempty"`
}

type job struct {
	id       int64
	user     string
	item     string
	part     string
	attempts int
	payload  Payload
}

type Config struct {
	DB       *sql.DB
	Store    *store.Store
	Accounts *accounts.Accounts
	Uploads  *uploads.Uploads
	Events   *events.Hub
	Plugins  plugins.Set
	Runner   plugins.Runner
	Tools    *plugins.Tools
	// Proxy is the guarded forward proxy for every fetch of a user's address.
	Proxy *url.URL
	// ClipDir keeps the pages sent by browsers until their job is done.
	ClipDir string
}

type Manager struct {
	Config
	client *http.Client
	// Delays are the waits before the first and second retry.
	Delays []time.Duration

	wake     chan struct{}
	mu       sync.Mutex
	active   map[int64]active
	progress map[string]float64 // item + " " + part
	workers  sync.WaitGroup
	stop     context.CancelFunc
	done     chan struct{}
	// sends keeps two saves of one address from making two items.
	sends sync.Mutex
}

type active struct {
	item, part string
	cancel     context.CancelFunc
}

func New(c Config) (*Manager, error) {
	if _, err := c.DB.Exec(schema); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(c.ClipDir, 0o700); err != nil {
		return nil, err
	}
	return &Manager{Config: c, Delays: []time.Duration{30 * time.Second, 2 * time.Minute},
		client: &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(c.Proxy), MaxIdleConns: 4, IdleConnTimeout: 30 * time.Second}},
		wake:   make(chan struct{}, 1), active: map[int64]active{}, progress: map[string]float64{}}, nil
}

// Start runs the queue until Stop. Jobs that were running when the program
// ended go back into the queue.
func (m *Manager) Start() error {
	_, err := m.DB.Exec(`DELETE FROM jobs WHERE state = ? AND EXISTS
		(SELECT 1 FROM jobs w WHERE w.item = jobs.item AND w.part = jobs.part AND w.state = ?)`, running, waiting)
	if err != nil {
		return err
	}
	if _, err := m.DB.Exec("UPDATE jobs SET state = ? WHERE state = ?", waiting, running); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.stop, m.done = cancel, make(chan struct{})
	go m.schedule(ctx)
	return nil
}

// Stop ends running jobs; they continue after the next start.
func (m *Manager) Stop() {
	m.stop()
	<-m.done
	m.workers.Wait()
}

func (m *Manager) Wake() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

// enqueue puts a part into the queue, replacing an older waiting job for it.
func (m *Manager) enqueue(user, item, part string, payload Payload) error {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = m.DB.Exec("INSERT OR REPLACE INTO jobs(user, item, part, state, runAfter, payload) VALUES(?,?,?,?,?,?)",
		user, item, part, waiting, time.Now().UnixMilli(), string(encoded))
	m.Wake()
	return err
}

// Forget drops the jobs of a deleted item and stops the running ones.
func (m *Manager) Forget(item string) {
	if _, err := m.DB.Exec("DELETE FROM jobs WHERE item = ?", item); err != nil {
		log.Println("jobs:", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.active {
		if a.item == item {
			a.cancel()
		}
	}
}

// schedule sleeps until something is added, finishes or becomes due.
func (m *Manager) schedule(ctx context.Context) {
	defer close(m.done)
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		next, err := m.startDue(ctx)
		if err != nil {
			log.Println("job queue:", err)
			next = time.Now().Add(time.Minute)
		}
		var due <-chan time.Time
		if !next.IsZero() {
			timer.Reset(max(time.Until(next), 0))
			due = timer.C
		}
		select {
		case <-ctx.Done():
			return
		case <-m.wake:
		case <-due:
		}
	}
}

// startDue starts every job that has a free worker and returns when the next
// delayed one is due.
func (m *Manager) startDue(ctx context.Context) (time.Time, error) {
	var next time.Time
	settings, err := m.Accounts.Settings()
	if err != nil {
		return next, err
	}
	rows, err := m.DB.Query("SELECT id, user, item, part, attempts, runAfter, payload FROM jobs WHERE state = ? ORDER BY id", waiting)
	if err != nil {
		return next, err
	}
	var queued []job
	var dues []time.Time
	for rows.Next() {
		var j job
		var runAfter int64
		var payload string
		if err := rows.Scan(&j.id, &j.user, &j.item, &j.part, &j.attempts, &runAfter, &payload); err != nil {
			rows.Close()
			return next, err
		}
		json.Unmarshal([]byte(payload), &j.payload)
		queued = append(queued, j)
		dues = append(dues, time.UnixMilli(runAfter))
	}
	if err := rows.Close(); err != nil {
		return next, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	videos, others, busy := 0, 0, map[string]bool{}
	for _, a := range m.active {
		busy[a.item+" "+a.part] = true
		if a.part == Video {
			videos++
		} else {
			others++
		}
	}
	for i, j := range queued {
		if dues[i].After(time.Now()) {
			if next.IsZero() || dues[i].Before(next) {
				next = dues[i]
			}
			continue
		}
		count, limit := &others, max(settings.Workers.Other, 1)
		if j.part == Video {
			count, limit = &videos, max(settings.Workers.Video, 1)
		}
		if *count >= limit || busy[j.item+" "+j.part] || ctx.Err() != nil {
			continue // a finishing job wakes the scheduler again
		}
		j.attempts++
		if _, err := m.DB.Exec("UPDATE jobs SET state = ?, attempts = ? WHERE id = ?", running, j.attempts, j.id); err != nil {
			return next, err
		}
		*count++
		busy[j.item+" "+j.part] = true
		jobContext, cancel := context.WithCancel(ctx)
		m.active[j.id] = active{item: j.item, part: j.part, cancel: cancel}
		m.workers.Add(1)
		go m.work(jobContext, ctx, j)
	}
	return next, nil
}

func (m *Manager) work(ctx, queue context.Context, j job) {
	defer m.workers.Done()
	err := m.execute(ctx, queue, j)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		log.Printf("job %s of item %s: %v", j.part, j.item, err)
	}
	m.mu.Lock()
	m.active[j.id].cancel()
	delete(m.active, j.id)
	delete(m.progress, j.item+" "+j.part)
	m.mu.Unlock()
	m.Wake()
}

// finishRow removes the job, or with a delay puts it back.
func (m *Manager) finishRow(j job, retryIn time.Duration, attempts int) error {
	if retryIn < 0 {
		_, err := m.DB.Exec("DELETE FROM jobs WHERE id = ?", j.id)
		return err
	}
	// if the part was asked for again meanwhile, that newer job stays
	_, err := m.DB.Exec("UPDATE OR IGNORE jobs SET state = ?, attempts = ?, runAfter = ? WHERE id = ?",
		waiting, attempts, time.Now().Add(retryIn).UnixMilli(), j.id)
	if err == nil {
		_, err = m.DB.Exec("DELETE FROM jobs WHERE id = ? AND state = ?", j.id, running)
	}
	return err
}

// pending reports whether another job for one of these parts is still to run.
func (m *Manager) pending(item string, except int64, parts ...string) (bool, error) {
	for _, part := range parts {
		var n int
		if err := m.DB.QueryRow("SELECT count(*) FROM jobs WHERE item = ? AND part = ? AND id != ?", item, part, except).Scan(&n); err != nil {
			return false, err
		}
		if n > 0 {
			return true, nil
		}
	}
	return false, nil
}

// report records the progress of a running job and shows it, at most once a second.
func (m *Manager) reporter(j job) func(float64) {
	var last time.Time
	return func(fraction float64) {
		m.mu.Lock()
		m.progress[j.item+" "+j.part] = fraction
		m.mu.Unlock()
		if time.Since(last) < time.Second {
			return
		}
		last = time.Now()
		if it, err := m.Store.Get(j.user, j.item); err == nil {
			m.Events.Publish(j.user, "item", m.View(it))
		}
	}
}

// Decorate adds the progress of running jobs to a view.
// It also says whether the item is hidden, which depends on the user's private tags,
// and who it is shared with.
func (m *Manager) Decorate(user string, v *store.View) {
	v.Hidden = m.Store.IsHidden(user, v.Private, v.Tags)
	m.sharing(user, v)
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, job := range v.Jobs {
		if job.State == store.Running {
			v.Jobs[i].Progress = m.progress[v.ID+" "+job.Part]
		}
	}
}

// View is an item as the API shows it.
func (m *Manager) View(it *store.Item) store.View {
	v := it.View()
	m.Decorate(it.User, &v)
	return v
}

func (m *Manager) clipPath(item string) string { return filepath.Join(m.ClipDir, item+".html") }
