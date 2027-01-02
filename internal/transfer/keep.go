package transfer

import (
	"archive/zip"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"keepit/internal/media"
	"keepit/internal/store"
	"keepit/internal/tags"
	"keepit/internal/uploads"
)

// Limits on what is unpacked, counted on the bytes that really come out.
const (
	maxEntries    = 200_000
	maxNote       = 10 << 20
	maxNotes      = 200 << 20
	maxAttachment = 2 << 30
)

// keepNote is the JSON file of one note in a Google Takeout export.
type keepNote struct {
	Title       string
	TextContent string
	ListContent []struct {
		Text      string
		IsChecked bool
	}
	Labels      []struct{ Name string }
	Annotations []struct{ URL string }
	Attachments []struct{ FilePath string }
	IsTrashed   *bool
	Created     json.Number `json:"createdTimestampUsec"`
	Edited      json.Number `json:"userEditedTimestampUsec"`
}

// found is a note, or a JSON file that could not be read.
type found struct {
	file   string
	note   keepNote
	broken bool
}

// archive looks up the files of the zip by name, and attachments also without
// their ending, which Takeout does not always write correctly.
type archive struct {
	files map[string]*zip.File
	stems map[string]*zip.File
}

func stem(name string) string { return strings.TrimSuffix(name, path.Ext(name)) }

func (j *Job) openKeep() (func() error, error) {
	reader, err := zip.OpenReader(j.File())
	if err != nil {
		return nil, BadFile("This .zip file is broken.")
	}
	if len(reader.File) > maxEntries {
		reader.Close()
		return nil, BadFile("This .zip holds too many files. In Google Takeout select only Keep.")
	}
	return func() error {
		defer reader.Close()
		return j.keep(reader.File)
	}, nil
}

// notes picks the notes by what the JSON holds, as the folder names are translated.
func (j *Job) notes(files []*zip.File) ([]found, archive, error) {
	a := archive{files: map[string]*zip.File{}, stems: map[string]*zip.File{}}
	notes, read := []found{}, 0
	for _, f := range files {
		if j.m.ctx.Err() != nil {
			return nil, a, errStopped
		}
		ext := strings.ToLower(path.Ext(f.Name))
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		if ext != ".json" {
			if ext != ".html" {
				a.files[f.Name], a.stems[stem(f.Name)] = f, f
			}
			continue
		}
		data, err := readEntry(f, maxNote)
		if err != nil {
			notes = append(notes, found{file: f.Name, broken: true})
			continue
		}
		if read += len(data); read > maxNotes {
			return nil, a, BadFile("This .zip holds too much to import at once. In Google Takeout select only Keep.")
		}
		var n keepNote
		err = json.Unmarshal(data, &n)
		isNote := n.IsTrashed != nil && (n.Created != "" || n.Edited != "")
		// Takeout holds other kinds of JSON too, which are not notes
		if err != nil && (n.IsTrashed != nil || !json.Valid(data)) {
			notes = append(notes, found{file: f.Name, broken: true})
		} else if err == nil && isNote {
			notes = append(notes, found{file: f.Name, note: n})
		}
	}
	return notes, a, nil
}

func readEntry(f *zip.File, limit int64) ([]byte, error) {
	source, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer source.Close()
	data, err := io.ReadAll(io.LimitReader(source, limit+1))
	if err == nil && int64(len(data)) > limit {
		err = errors.New("too large")
	}
	return data, err
}

func (j *Job) keep(files []*zip.File) error {
	notes, a, err := j.notes(files)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(notes, func(f found) bool { return !f.broken }) {
		return BadFile("No Google Keep notes were found in this .zip.")
	}
	j.total(len(notes))
	if err := j.sources(); err != nil {
		return err
	}
	for i, f := range notes {
		if j.m.ctx.Err() != nil {
			return errStopped
		}
		e := entry{name: stem(path.Base(f.file)), label: fmt.Sprintf("Note %d", i+1)}
		if f.broken {
			if err := j.fail(e, BadFile("The file of this note is broken.")); err != nil {
				return err
			}
			continue
		}
		if err := j.note(e, f, a); err != nil {
			return err
		}
	}
	return nil
}

// text is the note as Markdown: the words, the checklist and the links Keep showed below.
func (n keepNote) text() string {
	list := []string{}
	for _, line := range n.ListContent {
		box := "- [ ] "
		if line.IsChecked {
			box = "- [x] "
		}
		list = append(list, box+strings.ReplaceAll(line.Text, "\n", " "))
	}
	text := strings.TrimSpace(n.TextContent)
	if len(list) > 0 {
		text = strings.TrimSpace(text + "\n\n" + strings.Join(list, "\n"))
	}
	links := []string{}
	for _, a := range n.Annotations {
		if _, err := store.ParseURL(a.URL); err == nil && !strings.Contains(text, a.URL) && !slices.Contains(links, a.URL) {
			links = append(links, a.URL)
		}
	}
	return strings.TrimSpace(text + "\n\n" + strings.Join(links, "\n"))
}

func (n keepNote) created() time.Time {
	usec, err := cmp.Or(n.Created, n.Edited).Int64()
	if err != nil || usec <= 0 || usec >= 1<<53 {
		return time.Time{}
	}
	return time.UnixMicro(usec).UTC().Truncate(time.Second)
}

// key is the same for the same note in a later export, and differs between
// notes made in the same instant.
func (n keepNote) key() string {
	content := []string{n.Title, n.TextContent}
	for _, line := range n.ListContent {
		content = append(content, line.Text)
	}
	for _, a := range n.Attachments {
		content = append(content, a.FilePath)
	}
	encoded, _ := json.Marshal(content)
	sum := sha256.Sum256(encoded)
	return "keep:" + cmp.Or(n.Created, n.Edited).String() + ":" + hex.EncodeToString(sum[:8])
}

func (j *Job) note(e entry, f found, a archive) error {
	n := f.note
	e.known = true
	for _, label := range n.Labels {
		e.tags = append(e.tags, label.Name)
	}
	e.name = cmp.Or(strings.TrimSpace(n.Title), e.name)
	it := &store.Item{User: j.user, Title: strings.TrimSpace(n.Title), Text: n.text(), Tags: e.tags, Created: n.created(),
		State: store.State{Sources: []string{n.key()}}}
	if *n.IsTrashed || (it.Title == "" && it.Text == "" && len(n.Attachments) == 0) {
		j.count(skipped, e, "")
		return nil
	}
	if j.sourceSet[n.key()] {
		j.count(existing, e, "")
		return nil
	}
	if it.Title != "" {
		it.State.Edited = map[string]bool{"title": true}
	}
	it.SetPart("tags", store.Done, "")

	work, err := os.MkdirTemp(j.dir, "note-*")
	if err != nil {
		return j.fail(e, err)
	}
	defer os.RemoveAll(work)
	files, missing, err := j.attachments(work, f, a)
	if err != nil {
		return j.fail(e, err)
	}
	if err := j.create(it, files); err != nil {
		return j.fail(e, err)
	}
	j.sourceSet[n.key()] = true
	reason := ""
	if len(missing) > 0 {
		reason = "Added without these files, which are not in the .zip: " + strings.Join(missing, ", ")
	}
	j.count(added, e, reason)
	return nil
}

// create saves the note with its labels at once, so that a private one is never
// open for a moment.
func (j *Job) create(it *store.Item, files []media.Prepared) error {
	if len(files) == 0 {
		it.SetRuleTags(tags.Rules(it))
		return j.m.store.Create(it)
	}
	if err := j.m.store.Create(it); err != nil {
		return err
	}
	_, err := j.m.store.Update(j.user, it.ID, func(it *store.Item) error {
		for _, p := range files {
			if err := p.MoveInto(it); err != nil {
				return err
			}
		}
		it.SetRuleTags(tags.Rules(it))
		return nil
	})
	if err != nil {
		// without its source the next run tries again
		if deleteErr := j.m.store.Delete(j.user, it.ID); deleteErr != nil {
			log.Println("import:", deleteErr)
		}
	}
	return err
}

// attachments unpacks and examines the files of a note. They get names of our
// own; the names in the zip are only looked up, never written to.
func (j *Job) attachments(work string, f found, a archive) ([]media.Prepared, []string, error) {
	if len(f.note.Attachments) == 0 {
		return nil, nil, nil
	}
	room, err := j.m.uploads.Room(j.user)
	if err != nil {
		return nil, nil, err
	}
	var ready []media.Prepared
	var missing []string
	for i, attached := range f.note.Attachments {
		name := path.Join(path.Dir(f.file), attached.FilePath)
		source := a.files[name]
		if source == nil {
			source = a.stems[stem(name)]
		}
		if source == nil {
			missing = append(missing, path.Base(attached.FilePath))
			continue
		}
		target := filepath.Join(work, fmt.Sprintf("file-%d", i))
		size, err := unpack(source, target, min(room, maxAttachment))
		if errors.Is(err, errTooBig) {
			if room < maxAttachment {
				return nil, nil, uploads.ErrFull
			}
			return nil, nil, BadFile("A file of this note is too large.")
		}
		if errors.Is(err, zip.ErrChecksum) || errors.Is(err, zip.ErrFormat) || errors.Is(err, zip.ErrAlgorithm) ||
			errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, nil, BadFile("A file of this note is broken in the .zip.")
		}
		if err != nil {
			return nil, nil, err
		}
		room -= size
		p, err := media.Prepare(j.m.ctx, target, path.Base(source.Name), "keep:"+source.Name)
		if err != nil {
			return nil, nil, err
		}
		ready = append(ready, p)
	}
	return ready, missing, nil
}

var errTooBig = errors.New("too big")

func unpack(f *zip.File, target string, limit int64) (int64, error) {
	source, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer source.Close()
	file, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fs.FileMode(0o600))
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(file, io.LimitReader(source, limit+1))
	if err == nil && n > limit {
		err = errTooBig
	}
	return n, errors.Join(err, file.Close())
}
