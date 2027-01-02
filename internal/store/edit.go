package store

import (
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// This file holds every rule about who may change what: edits by the user are
// remembered, and fetched results never undo them.

func cleanTitle(title string) string {
	title = strings.Join(strings.FieldsFunc(title, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if runes := []rune(title); len(runes) > 300 {
		title = string(runes[:300])
	}
	return title
}

func cleanText(text string) string {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\x00", "")
	return strings.TrimRight(text, "\n")
}

// JoinText puts the parts of a text below each other, leaving out empty ones.
func JoinText(parts ...string) string {
	kept := []string{}
	for _, part := range parts {
		if part = strings.TrimSpace(cleanText(part)); part != "" {
			kept = append(kept, part)
		}
	}
	return strings.Join(kept, "\n\n---\n\n")
}

// AddNote brings a note from an import to the item; one it has already is left alone.
func (it *Item) AddNote(note string) {
	note = JoinText(note)
	if note == "" || strings.Contains(it.State.Note, note) {
		return
	}
	it.State.Note = JoinText(it.State.Note, note)
	if !strings.Contains(it.Text, note) {
		it.Text = JoinText(note, it.Text)
	}
}

func (it *Item) markEdited(field string) {
	if it.State.Edited == nil {
		it.State.Edited = map[string]bool{}
	}
	it.State.Edited[field] = true
}

func (it *Item) EditTitle(title string) {
	if title = cleanTitle(title); title != it.Title {
		it.Title = title
		it.markEdited("title")
	}
}

func (it *Item) EditText(text string) {
	if text = cleanText(text); text != it.Text {
		it.Text = text
		it.markEdited("text")
	}
}

// EditTags is the user's new tag list: what disappeared stays removed, and what
// is new is the user's own.
func (it *Item) EditTags(tags []string) {
	before := it.Tags
	it.setTags(tags)
	for _, t := range it.Tags {
		if !slices.Contains(before, t) {
			it.own(t)
		}
	}
}

func (it *Item) setTags(tags []string) {
	tags = normalTags(tags)
	for _, old := range it.Tags {
		if !slices.Contains(tags, old) && !slices.Contains(it.State.RemovedTags, old) {
			it.State.RemovedTags = append(it.State.RemovedTags, old)
		}
	}
	it.State.RemovedTags = slices.DeleteFunc(it.State.RemovedTags, func(t string) bool { return slices.Contains(tags, t) })
	it.Tags = tags
}

// own records that the user wants this tag, so sharing it needs no question.
func (it *Item) own(tag string) {
	it.State.NotShared = slices.DeleteFunc(it.State.NotShared, func(t string) bool { return t == tag })
	if !slices.Contains(it.State.OwnTags, tag) {
		it.State.OwnTags = append(it.State.OwnTags, tag)
	}
}

// OwnAll marks every tag of a new item as typed by the user.
func (it *Item) OwnAll() { it.State.OwnTags = normalTags(it.Tags) }

// pruneTagState forgets what was said about tags the item does not have, so a
// tag that comes back later waits again.
func (it *Item) pruneTagState() {
	gone := func(t string) bool { return !slices.Contains(it.Tags, t) }
	it.State.OwnTags = slices.DeleteFunc(it.State.OwnTags, gone)
	it.State.NotShared = slices.DeleteFunc(it.State.NotShared, gone)
}

// replaceTag renames or (with an empty target) removes one tag. With free the new
// name was unused, so what was said about the old one goes with it; otherwise only
// what the item already had on the new name stays.
func (it *Item) replaceTag(old, target string, free bool) {
	had := slices.Contains(it.Tags, target)
	own, no := slices.Contains(it.State.OwnTags, old), slices.Contains(it.State.NotShared, old)
	tags := slices.DeleteFunc(slices.Clone(it.Tags), func(t string) bool { return t == old })
	if target != "" {
		tags = append(tags, target)
	}
	it.setTags(tags)
	if !free || had || target == "" {
		return
	}
	if own {
		it.State.OwnTags = append(it.State.OwnTags, target)
	}
	if no {
		it.State.NotShared = append(it.State.NotShared, target)
	}
}

// AddTags adds automatic tags, leaving out any the user removed.
func (it *Item) AddTags(tags []string) {
	for _, t := range normalTags(tags) {
		if !slices.Contains(it.Tags, t) && !slices.Contains(it.State.RemovedTags, t) {
			it.Tags = append(it.Tags, t)
		}
	}
}

// SetRuleTags keeps the type and site tags in step with what the item holds.
func (it *Item) SetRuleTags(tags []string) {
	tags = normalTags(tags)
	it.Tags = slices.DeleteFunc(it.Tags, func(t string) bool {
		return slices.Contains(it.State.RuleTags, t) && !slices.Contains(tags, t)
	})
	it.State.RuleTags = tags
	it.AddTags(tags)
}

// ApplyText takes fetched title and text. A field the user edited is never
// touched. With fillOnly a field that already has a value is also kept. A note
// from an import stays above the fetched text.
func (it *Item) ApplyText(title, text string, fillOnly bool) {
	title, text = cleanTitle(title), cleanText(text)
	if text != "" && it.State.Note != "" {
		text = JoinText(it.State.Note, text)
	}
	if title != "" && !it.State.Edited["title"] && !(fillOnly && it.Title != "") {
		it.Title = title
	}
	if text != "" && !it.State.Edited["text"] && !(fillOnly && it.Text != "") {
		it.Text = text
	}
}

// Has reports whether a fetched file is already there or was removed by the user.
func (it *Item) Has(key, hash string) bool {
	same := func(m Media) bool { return (key != "" && m.Key == key) || (hash != "" && m.Hash == hash) }
	if slices.ContainsFunc(it.Media, same) {
		return true
	}
	return slices.ContainsFunc(it.State.Removed, func(r Removed) bool { return same(r.Media) })
}

// NewMediaID returns an id that was never used before in this item.
func (it *Item) NewMediaID() string {
	it.State.NextMedia++
	return "m" + strconv.Itoa(it.State.NextMedia)
}

func (it *Item) RemoveMedia(id string, at time.Time) bool {
	i := slices.IndexFunc(it.Media, func(m Media) bool { return m.ID == id })
	if i < 0 {
		return false
	}
	it.State.Removed = append(it.State.Removed, Removed{Media: it.Media[i], At: at, Position: i})
	it.Media = slices.Delete(it.Media, i, i+1)
	return true
}

// RestoreMedia puts a removed file back where it was.
func (it *Item) RestoreMedia(id string) bool {
	i := slices.IndexFunc(it.State.Removed, func(r Removed) bool { return r.ID == id && !r.Purged })
	if i < 0 {
		return false
	}
	r := it.State.Removed[i]
	it.Media = slices.Insert(it.Media, min(max(r.Position, 0), len(it.Media)), r.Media)
	it.State.Removed = slices.Delete(it.State.Removed, i, i+1)
	return true
}

// Reorder puts the listed media first in the given order; unlisted ones follow.
func (it *Item) Reorder(order []string) {
	rank := map[string]int{}
	for i, id := range order {
		rank[id] = i + 1
	}
	position := func(m Media) int {
		if r := rank[m.ID]; r > 0 {
			return r
		}
		return len(order) + 1
	}
	slices.SortStableFunc(it.Media, func(a, b Media) int { return position(a) - position(b) })
}
