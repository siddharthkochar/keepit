package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// item.md is a small front matter (one "key: JSON value" per line, which is also
// valid YAML) followed by the text.

func encodeMarkdown(it *Item) []byte {
	var b strings.Builder
	line := func(key string, value any) {
		b.WriteString(key + ": " + encodeValue(value) + "\n")
	}
	b.WriteString("---\n")
	line("id", it.ID)
	line("title", it.Title)
	line("url", it.URL)
	line("site", it.Site)
	line("created", it.Created.UTC().Format(time.RFC3339))
	line("updated", it.Updated.UTC().Format(time.RFC3339))
	line("tags", it.Tags)
	b.WriteString("media:\n")
	for _, m := range it.Media {
		b.WriteString("  - " + encodeValue(m) + "\n")
	}
	b.WriteString("---\n")
	if it.Text != "" {
		b.WriteString(it.Text + "\n")
	}
	return []byte(b.String())
}

func encodeValue(value any) string {
	var b strings.Builder
	encoder := json.NewEncoder(&b)
	encoder.SetEscapeHTML(false)
	encoder.Encode(value)
	return strings.TrimSuffix(b.String(), "\n")
}

var errNoFrontMatter = errors.New("item.md has no front matter")

func decodeMarkdown(data []byte, it *Item) error {
	content := strings.ReplaceAll(strings.TrimPrefix(string(data), "\ufeff"), "\r\n", "\n")
	rest, found := strings.CutPrefix(content, "---\n")
	if !found {
		return errNoFrontMatter
	}
	head, body, found := strings.Cut(rest, "\n---\n")
	if !found {
		head, found = strings.CutSuffix(rest, "\n---")
	}
	if !found {
		return errNoFrontMatter
	}
	it.Tags, it.Media = []string{}, []Media{}
	for _, line := range strings.Split(head, "\n") {
		if entry, isMedia := strings.CutPrefix(line, "  - "); isMedia {
			var m Media
			if json.Unmarshal([]byte(entry), &m) == nil && m.ID != "" && m.File == filepath.Base(m.File) {
				it.Media = append(it.Media, m)
			}
			continue
		}
		key, value, _ := strings.Cut(line, ":")
		value = strings.TrimSpace(value)
		switch key {
		case "title":
			it.Title = cleanTitle(decodeString(value))
		case "url":
			it.URL = decodeString(value)
		case "site":
			it.Site = decodeString(value)
		case "created":
			it.Created, _ = time.Parse(time.RFC3339, decodeString(value))
		case "updated":
			it.Updated, _ = time.Parse(time.RFC3339, decodeString(value))
		case "tags":
			it.Tags = decodeList(value)
		}
	}
	it.Text = cleanText(body)
	return nil
}

func decodeString(value string) string {
	var s string
	if json.Unmarshal([]byte(value), &s) == nil {
		return s
	}
	return value // written by hand without quotes
}

func decodeList(value string) []string {
	var list []string
	if json.Unmarshal([]byte(value), &list) != nil {
		list = strings.Split(strings.Trim(value, "[]"), ",")
	}
	return normalTags(list)
}

func hash(data string) string {
	sum := sha256.Sum256([]byte(data))
	return hex.EncodeToString(sum[:12])
}

// load reads an item folder. It reports whether item.md was changed outside the
// program, in which case the changes are already recorded as the user's edits.
func load(dir, user, id string) (*Item, bool, error) {
	markdown, err := os.ReadFile(filepath.Join(dir, "item.md"))
	if err != nil {
		return nil, false, err
	}
	it := &Item{ID: id, User: user, dir: dir}
	if err := decodeMarkdown(markdown, it); err != nil {
		return nil, false, err
	}
	state, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return it, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if err := json.Unmarshal(state, &it.State); err != nil {
		return nil, false, err
	}
	written := it.State.Written
	current := hash(string(markdown))
	if current == written.Hash || current == written.PrevHash {
		// state.json may be newer than item.md after a power failure
		it.pruneTagState()
		return it, false, nil
	}
	adoptHandEdits(it, written)
	it.pruneTagState()
	return it, true, nil
}

func adoptHandEdits(it *Item, written Written) {
	if hash(it.Title) != written.Title {
		it.markEdited("title")
	}
	if hash(it.Text) != written.Text {
		it.markEdited("text")
	}
	for _, tag := range written.Tags {
		if !slices.Contains(it.Tags, tag) && !slices.Contains(it.State.RemovedTags, tag) {
			it.State.RemovedTags = append(it.State.RemovedTags, tag)
		}
	}
	it.State.RemovedTags = slices.DeleteFunc(it.State.RemovedTags, func(t string) bool { return slices.Contains(it.Tags, t) })
	for _, m := range written.Media {
		if _, kept := it.FindMedia(m.ID); !kept {
			it.State.Removed = append(it.State.Removed, Removed{Media: m, At: time.Now().UTC()})
		}
	}
}

// save writes state.json first: if the power fails between the two files, the
// marks protecting the user's edits are already there.
func save(it *Item) error {
	it.pruneTagState()
	markdown := encodeMarkdown(it)
	previous, err := os.ReadFile(filepath.Join(it.dir, "item.md"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	it.State.Written = Written{Hash: hash(string(markdown)), PrevHash: hash(string(previous)),
		Title: hash(it.Title), Text: hash(it.Text), Tags: it.Tags, Media: it.Media}
	state, err := json.MarshalIndent(it.State, "", " ")
	if err != nil {
		return err
	}
	if err := WriteAtomic(filepath.Join(it.dir, "state.json"), state); err != nil {
		return err
	}
	if string(previous) == string(markdown) {
		return nil
	}
	return WriteAtomic(filepath.Join(it.dir, "item.md"), markdown)
}

// signature changes whenever something a user can see and edit changes.
func signature(it *Item) string {
	trashed := ""
	if it.State.TrashedAt != nil {
		trashed = it.State.TrashedAt.Format(time.RFC3339)
	}
	return hash(encodeValue([]any{it.URL, it.Title, it.Text, it.Tags, it.Media, trashed, it.State.Private}))
}
