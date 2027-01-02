// Package transfer brings items over from other apps and writes them out as a zip.
package transfer

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"keepit/internal/events"
	"keepit/internal/jobs"
	"keepit/internal/store"
	"keepit/internal/uploads"
)

var (
	ErrBusy    = errors.New("An import is already running.")
	errStopped = errors.New("The import was stopped.")
	errUnknown = BadFile("This is not a Google Keep .zip or a Raindrop .csv file.")
)

// BadFile says why a file cannot be imported at all.
type BadFile string

func (e BadFile) Error() string { return string(e) }

// States of an import.
const (
	Idle    = "idle"
	Running = "running"
	Done    = "done"
	Failed  = "failed"
)

const maxProblems = 200

// Status is how far the last import of a user got.
type Status struct {
	State    string    `json:"state"`
	Kind     string    `json:"kind"` // keep or raindrop
	Total    int       `json:"total"`
	Done     int       `json:"done"`
	Added    int       `json:"added"`
	Existing int       `json:"existing"`
	Skipped  int       `json:"skipped"`
	Failed   int       `json:"failed"`
	Message  string    `json:"message"`
	Problems []Problem `json:"problems"`
}

// Problem is one entry that could not be imported, or only partly.
type Problem struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
	entry  entry
}

// entry is what is known of one note or row, to name it without giving away a private one.
type entry struct {
	name  string
	label string // says where it is without naming it
	tags  []string
	known bool // the tags could be read
}

// outcome of one entry.
type outcome int

const (
	added outcome = iota
	existing
	skipped
	failed
)

type Importer struct {
	store   *store.Store
	jobs    *jobs.Manager
	uploads *uploads.Uploads
	events  *events.Hub

	mu      sync.Mutex
	runs    map[string]*Status
	ctx     context.Context
	stop    context.CancelFunc
	workers sync.WaitGroup
}

func New(s *store.Store, j *jobs.Manager, u *uploads.Uploads, e *events.Hub) *Importer {
	ctx, stop := context.WithCancel(context.Background())
	return &Importer{store: s, jobs: j, uploads: u, events: e, runs: map[string]*Status{}, ctx: ctx, stop: stop}
}

// Close stops the running imports and waits until their working folders are gone.
func (m *Importer) Close() {
	m.mu.Lock()
	m.stop()
	m.mu.Unlock()
	m.workers.Wait()
}

// Job is one import, from the arrival of its file to its end.
type Job struct {
	m         *Importer
	user      string
	dir       string
	previous  *Status
	status    *Status
	sourceSet map[string]bool
}

// File is where the file to import has to be written.
func (j *Job) File() string { return filepath.Join(j.dir, "import") }

// Begin keeps the user's place, so that only one import runs at a time. The
// caller writes the file and then calls Start, or Abort.
func (m *Importer) Begin(user string) (*Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ctx.Err() != nil {
		return nil, errStopped
	}
	previous := m.runs[user]
	if previous != nil && previous.State == Running {
		return nil, ErrBusy
	}
	dir, err := m.store.TempDir(user)
	if err != nil {
		return nil, err
	}
	j := &Job{m: m, user: user, dir: dir, previous: previous, status: &Status{State: Running}}
	m.runs[user] = j.status
	return j, nil
}

// Abort gives the place back when no file arrived or it cannot be read.
func (j *Job) Abort() {
	os.RemoveAll(j.dir)
	j.m.mu.Lock()
	defer j.m.mu.Unlock()
	if j.previous == nil {
		delete(j.m.runs, j.user)
		return
	}
	j.m.runs[j.user] = j.previous
}

// Start looks at what the file is and imports it in the background. video says
// whether videos of links are downloaded too.
func (j *Job) Start(video bool) error {
	kind, run, err := j.open(video)
	if err != nil {
		j.Abort()
		return err
	}
	j.m.mu.Lock()
	if j.m.ctx.Err() != nil {
		j.m.mu.Unlock()
		j.Abort()
		return errStopped
	}
	j.status.Kind = kind
	j.m.workers.Add(1)
	j.m.mu.Unlock()
	go func() {
		defer j.m.workers.Done()
		err := run()
		if removeErr := os.RemoveAll(j.dir); removeErr != nil {
			log.Println("import:", removeErr)
		}
		j.end(err)
		j.m.events.Publish(j.user, "tags", struct{}{})
	}()
	return nil
}

// open finds out the format from the content of the file.
func (j *Job) open(video bool) (string, func() error, error) {
	file, err := os.Open(j.File())
	if err != nil {
		return "", nil, err
	}
	head := make([]byte, 4)
	n, err := io.ReadFull(file, head)
	file.Close()
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return "", nil, err
	}
	head = head[:n]
	switch {
	case bytes.HasPrefix(head, []byte("PK")):
		run, err := j.openKeep()
		return "keep", run, err
	case bytes.HasPrefix(head, []byte{0x1f, 0x8b}):
		return "", nil, BadFile("This is a .tgz file. In Google Takeout choose .zip and try again.")
	}
	run, err := j.openRaindrop(video)
	return "raindrop", run, err
}

func (j *Job) end(err error) {
	j.m.mu.Lock()
	defer j.m.mu.Unlock()
	var bad BadFile
	switch {
	case err == nil:
		j.status.State = Done
		return
	case j.m.ctx.Err() != nil:
		j.status.Message = errStopped.Error()
	case errors.As(err, &bad), errors.Is(err, store.ErrNoDrive):
		j.status.Message = err.Error()
	default:
		log.Println("import:", err)
		j.status.Message = "The import stopped because something went wrong on the server."
	}
	j.status.State = Failed
}

func (j *Job) total(n int) {
	j.m.mu.Lock()
	defer j.m.mu.Unlock()
	j.status.Total = n
}

// count records the end of one entry.
func (j *Job) count(what outcome, e entry, reason string) {
	j.m.mu.Lock()
	defer j.m.mu.Unlock()
	s := j.status
	s.Done++
	switch what {
	case added:
		s.Added++
	case existing:
		s.Existing++
	case skipped:
		s.Skipped++
	case failed:
		s.Failed++
	}
	if reason != "" && len(s.Problems) < maxProblems {
		s.Problems = append(s.Problems, Problem{Name: e.name, Reason: reason, entry: e})
	}
}

// fail records an entry that could not be imported. It returns an error when
// there is no point in going on.
func (j *Job) fail(e entry, err error) error {
	if j.m.ctx.Err() != nil {
		return errStopped
	}
	if errors.Is(err, store.ErrNoDrive) {
		return err
	}
	var bad BadFile
	reason := "KeepIt could not save this entry."
	switch {
	case errors.As(err, &bad), errors.Is(err, store.ErrBadURL), errors.Is(err, uploads.ErrFull):
		reason = err.Error()
	default:
		log.Println("import:", err)
	}
	j.count(failed, e, reason)
	return nil
}

// sources reads which entries were imported before, Trash included.
func (j *Job) sources() error {
	refs, err := j.m.store.All(j.user)
	if err != nil {
		return err
	}
	j.sourceSet = map[string]bool{}
	for _, ref := range refs {
		if j.m.ctx.Err() != nil {
			return errStopped
		}
		it, err := j.m.store.Get(j.user, ref.ID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		for _, source := range it.State.Sources {
			j.sourceSet[source] = true
		}
	}
	return nil
}

// Status is the user's last import. While the private items are locked, a
// private entry is not named.
func (m *Importer) Status(user string, unlocked bool) Status {
	m.mu.Lock()
	s := Status{State: Idle}
	if last := m.runs[user]; last != nil {
		s = *last
		s.Problems = slices.Clone(last.Problems)
	}
	m.mu.Unlock()
	if s.Problems == nil {
		s.Problems = []Problem{}
	}
	if unlocked || len(s.Problems) == 0 {
		return s
	}
	private := m.store.PrivateTags(user)
	for i, p := range s.Problems {
		hidden := !p.entry.known && len(private) > 0
		hidden = hidden || slices.ContainsFunc(p.entry.tags, func(t string) bool { return slices.Contains(private, store.NormalTag(t)) })
		if hidden {
			s.Problems[i] = Problem{Name: p.entry.label, Reason: "This entry was not fully imported. Open your private items to see more."}
		}
	}
	return s
}
