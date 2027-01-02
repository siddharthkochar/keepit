package transfer

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"keepit/internal/store"
)

// A Raindrop export is a small table; one broken quote must not fill the memory.
const maxCSV = 50 << 20

// row is one record of the table; line and last differ for broken lines that
// could not be told apart.
type row struct {
	line, last int
	values     map[string]string
	broken     bool
}

// openRaindrop reads a Raindrop.io CSV export. Columns are found by their names.
func (j *Job) openRaindrop(video bool) (func() error, error) {
	info, err := os.Stat(j.File())
	if err != nil {
		return nil, err
	}
	if info.Size() > maxCSV {
		return nil, errUnknown
	}
	data, err := os.ReadFile(j.File())
	if err != nil {
		return nil, err
	}
	reader := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte("\ufeff"))))
	reader.FieldsPerRecord = -1
	header, err := reader.Read()
	if err != nil {
		return nil, errUnknown
	}
	for i, name := range header {
		header[i] = strings.ToLower(strings.TrimSpace(name))
	}
	if !slices.Contains(header, "url") || !slices.Contains(header, "title") {
		return nil, errUnknown
	}
	rows := []row{}
	for {
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		var parse *csv.ParseError
		if errors.As(err, &parse) {
			rows = append(rows, row{line: parse.StartLine, last: parse.Line, broken: true})
			continue
		}
		if err != nil {
			return nil, errUnknown
		}
		line, _ := reader.FieldPos(0)
		values := map[string]string{}
		for i, value := range record {
			if i < len(header) {
				values[header[i]] = strings.TrimSpace(value)
			}
		}
		rows = append(rows, row{line: line, last: line, values: values})
	}
	return func() error { return j.raindrop(rows, video) }, nil
}

func (j *Job) raindrop(rows []row, video bool) error {
	j.total(len(rows))
	if err := j.sources(); err != nil {
		return err
	}
	for _, r := range rows {
		if j.m.ctx.Err() != nil {
			return errStopped
		}
		e := entry{label: fmt.Sprintf("Line %d", r.line)}
		reason := BadFile("This line of the file is broken.")
		if r.last > r.line {
			e.label = fmt.Sprintf("Lines %d to %d", r.line, r.last)
			reason = "These lines could not be read because of a broken quote."
		}
		e.name = e.label
		if r.broken {
			if err := j.fail(e, reason); err != nil {
				return err
			}
			continue
		}
		if err := j.bookmark(e, r.values, video); err != nil {
			return err
		}
	}
	return nil
}

func (j *Job) bookmark(e entry, v map[string]string, video bool) error {
	address, title := v["url"], v["title"]
	tags := strings.Split(v["tags"], ",")
	if folder := v["folder"]; folder != "" && !strings.EqualFold(folder, "Unsorted") {
		tags = append(tags, folder)
	}
	e.tags, e.known = tags, true
	if name := []rune(strings.TrimSpace(title + " " + address)); len(name) > 0 {
		e.name = string(name[:min(len(name), 100)])
	}
	u, err := store.ParseURL(address)
	if err != nil {
		return j.fail(e, err)
	}
	key := "raindrop:" + v["id"]
	if v["id"] == "" {
		key = "raindrop:" + store.URLKey(u) + "|" + v["created"]
	}
	if j.sourceSet[key] {
		j.count(existing, e, "")
		return nil
	}
	notes := []string{}
	for _, part := range []string{v["note"], v["excerpt"], v["highlights"]} {
		if part != "" && part != title && !slices.Contains(notes, part) {
			notes = append(notes, part)
		}
	}
	it := &store.Item{User: j.user, URL: address, Title: title, Tags: tags, Created: date(v["created"]),
		State: store.State{Sources: []string{key}}}
	there, err := j.m.jobs.Import(it, strings.Join(notes, "\n\n"), video)
	if err != nil {
		return j.fail(e, err)
	}
	j.sourceSet[key] = true
	if there {
		reason := ""
		if v["note"] != "" || v["highlights"] != "" {
			reason = "You already have this link. It was left as it is, so the note from Raindrop was not added."
		}
		j.count(existing, e, reason)
		return nil
	}
	j.count(added, e, "")
	return nil
}

// date reads an ISO 8601 date or a Unix time; the zero time means "now".
func date(value string) time.Time {
	if t, err := time.Parse(time.RFC3339, value); err == nil {
		return t.UTC().Truncate(time.Second)
	}
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil && seconds > 0 && seconds < 1<<33 {
		return time.Unix(seconds, 0).UTC()
	}
	return time.Time{}
}
