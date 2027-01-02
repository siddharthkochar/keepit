// Package store keeps items as folders of files (the truth) with a SQLite
// index beside them that can be rebuilt at any time.
package store

import (
	"slices"
	"strings"
	"time"
)

// Part states.
const (
	Waiting = "waiting"
	Running = "running"
	Done    = "done"
	Failed  = "failed"
	None    = "none"
)

var PartNames = []string{"text", "images", "video", "tags"}

type Media struct {
	ID       string  `json:"id"`
	File     string  `json:"file"`
	Type     string  `json:"type"` // image, video or file
	Name     string  `json:"name"`
	Mime     string  `json:"mime"`
	Size     int64   `json:"size"`
	Width    int     `json:"width,omitempty"`
	Height   int     `json:"height,omitempty"`
	Duration float64 `json:"duration,omitempty"`
	// Key names where a fetched file came from and Hash its content, so that a
	// removed file is not fetched back.
	Key   string `json:"key,omitempty"`
	Hash  string `json:"hash,omitempty"`
	Thumb bool   `json:"thumb,omitempty"`
}

type Removed struct {
	Media
	// Position is the place it had, for undo.
	Position int       `json:"position,omitempty"`
	At       time.Time `json:"at"`
	Purged   bool      `json:"purged,omitempty"`
}

type Part struct {
	State   string `json:"state"`
	Message string `json:"message,omitempty"`
}

// State is state.json: everything about an item that item.md does not show.
type State struct {
	Version      int             `json:"version"`
	TrashedAt    *time.Time      `json:"trashedAt,omitempty"`
	Edited       map[string]bool `json:"edited,omitempty"`
	RemovedTags  []string        `json:"removedTags,omitempty"`
	RuleTags     []string        `json:"ruleTags,omitempty"`
	Removed      []Removed       `json:"removedMedia,omitempty"`
	NextMedia    int             `json:"nextMedia"`
	Parts        map[string]Part `json:"parts,omitempty"`
	NeedsBrowser bool            `json:"needsBrowser,omitempty"`
	Private      bool            `json:"private,omitempty"`
	// OwnTags are the tags the user put on this item, NotShared the ones they
	// said "No" to sharing. A shared tag in neither list waits for an answer.
	OwnTags   []string `json:"ownTags,omitempty"`
	NotShared []string `json:"notShared,omitempty"`
	// Note is what the user wrote about a link in another app. Fetched text goes
	// below it. Sources name the entries of an import that led to this item.
	Note    string   `json:"note,omitempty"`
	Sources []string `json:"sources,omitempty"`
	Written Written  `json:"written"`
}

// Written remembers what the program last put into item.md, so that edits made
// to the file by hand are noticed.
type Written struct {
	Hash     string   `json:"hash"`
	PrevHash string   `json:"prevHash,omitempty"`
	Title    string   `json:"title"`
	Text     string   `json:"text"`
	Tags     []string `json:"tags,omitempty"`
	Media    []Media  `json:"media,omitempty"`
}

type Item struct {
	ID      string
	User    string
	URL     string
	Site    string
	Title   string
	Text    string
	Tags    []string
	Created time.Time
	Updated time.Time
	Media   []Media
	State   State
	dir     string
}

// Dir is the item's folder.
func (it *Item) Dir() string { return it.dir }

// Kind is derived from what the item holds.
func (it *Item) Kind() string {
	images := false
	for _, m := range it.Media {
		if m.Type == "video" {
			return "video"
		}
		images = images || m.Type == "image"
	}
	short := len(it.Text) < 600
	if it.URL == "" {
		if images && it.Text == "" {
			return "image"
		}
		return "note"
	}
	if images && short {
		return "image"
	}
	return "article"
}

// Complete is true when nothing is waiting, running or failed.
func (it *Item) Complete() bool {
	for _, p := range it.State.Parts {
		if p.State != Done && p.State != None {
			return false
		}
	}
	return true
}

func (it *Item) SetPart(name, state, message string) {
	if it.State.Parts == nil {
		it.State.Parts = map[string]Part{}
	}
	it.State.Parts[name] = Part{State: state, Message: message}
}

func (it *Item) FindMedia(id string) (Media, bool) {
	for _, m := range it.Media {
		if m.ID == id {
			return m, true
		}
	}
	return Media{}, false
}

// Bytes is the disk space of the item's media, removed files included until purged.
func (it *Item) Bytes() int64 {
	var total int64
	for _, m := range it.Media {
		total += m.Size
	}
	for _, r := range it.State.Removed {
		if !r.Purged {
			total += r.Size
		}
	}
	return total
}

// NormalTag is the stored form of a tag name.
func NormalTag(tag string) string {
	tag = strings.ToLower(strings.TrimLeft(strings.TrimSpace(tag), "#"))
	tag = strings.Join(strings.FieldsFunc(tag, func(r rune) bool {
		return r <= ' ' || r == '/' || r == '\\' || r == ',' || r == '"' || r == 0x7f
	}), "-")
	if runes := []rune(tag); len(runes) > 40 {
		tag = string(runes[:40])
	}
	if tag == "." || tag == ".." {
		return ""
	}
	return tag
}

func normalTags(tags []string) []string {
	out := []string{}
	for _, t := range tags {
		if t = NormalTag(t); t != "" && !slices.Contains(out, t) && len(out) < 50 {
			out = append(out, t)
		}
	}
	return out
}
