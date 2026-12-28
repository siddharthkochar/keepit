package search

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Hit is one result; Field says where it matched and Line shows the match.
type Hit struct {
	ID    string
	Field string // title, tag, file or text
	Line  string
}

const (
	maxWords    = 10
	maxTextHits = 1000
	// below this many title and tag matches, spelling mistakes are looked for
	fewHits = 5
)

type results struct {
	hits []Hit
	seen map[string]bool
}

func (r *results) add(h Hit) {
	if !r.seen[h.ID] {
		r.seen[h.ID] = true
		r.hits = append(r.hits, h)
	}
}

// metaHit says whether the words were found in the title or among the tags.
func metaHit(id string, e *entry, words []string) Hit {
	for _, w := range words {
		if !strings.Contains(e.lowTitle, w) {
			for _, tag := range e.tags {
				if strings.Contains(tag, w) {
					return Hit{ID: id, Field: "tag", Line: "#" + tag}
				}
			}
		}
	}
	return Hit{ID: id, Field: "title", Line: e.title}
}

func containsAll(text string, words []string) bool {
	for _, w := range words {
		if !strings.Contains(text, w) {
			return false
		}
	}
	return true
}

// Search returns matches: title and tag first (exact, then near), then
// attached file names, then text. Cancelling ctx stops the programs.
func (x *Index) Search(ctx context.Context, user, query string) ([]Hit, error) {
	words := strings.Fields(strings.ToLower(strings.ReplaceAll(query, "\x00", "")))
	if len(words) == 0 {
		return nil, nil
	}
	words = words[:min(len(words), maxWords)]
	u, err := x.user(user)
	if err != nil {
		return nil, err
	}
	r := &results{seen: map[string]bool{}}

	u.mu.Lock()
	ids := make([]string, 0, len(u.live))
	for id := range u.live {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	slices.Reverse(ids) // ids sort by creation time: newest first
	for _, id := range ids {
		if containsAll(u.live[id].meta, words) {
			r.add(metaHit(id, u.live[id], words))
		}
	}
	list := u.fzfList(ids)
	u.mu.Unlock()

	fuzzy, err := fzf(ctx, list, words)
	if err != nil {
		return nil, err
	}

	u.mu.RLock()
	for _, id := range fuzzy {
		if e := u.live[id]; e != nil && all(words, func(w string) bool { return near(e.meta, w) }) {
			r.add(metaHit(id, e, words))
		}
	}
	if len(r.hits) < fewHits {
		for _, id := range ids {
			if e := u.live[id]; e != nil && all(words, func(w string) bool { return misspelt(e.meta, w) }) {
				r.add(metaHit(id, e, words))
			}
		}
	}
	for _, id := range ids {
		e := u.live[id]
		if e == nil || e.files == "" || !all(words, func(w string) bool { return strings.Contains(e.meta, w) || strings.Contains(e.files, w) }) {
			continue
		}
		for _, name := range strings.Fields(e.files) {
			if slices.ContainsFunc(words, func(w string) bool { return strings.Contains(name, w) }) {
				r.add(Hit{ID: id, Field: "file", Line: name})
				break
			}
		}
	}
	u.mu.RUnlock()

	if err := u.ripgrep(ctx, words, r); err != nil {
		return nil, err
	}
	return r.hits, ctx.Err()
}

func all(words []string, test func(string) bool) bool {
	for _, w := range words {
		if !test(w) {
			return false
		}
	}
	return true
}

func (u *userFile) fzfList(ids []string) []byte {
	if u.list == nil {
		var b bytes.Buffer
		for _, id := range ids {
			b.WriteString(id + "\t" + u.live[id].meta + "\n")
		}
		u.list = b.Bytes()
	}
	return u.list
}

func command(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	// no settings from the environment may change how the words are read
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "LANG=C.UTF-8"}
	return cmd
}

func noMatch(err error) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.ExitCode() == 1
}

// fzf matches letters in order, which allows left out letters.
func fzf(ctx context.Context, list []byte, words []string) ([]string, error) {
	var terms []string
	for _, w := range words {
		// these characters are fzf's own query syntax
		if w = strings.NewReplacer("'", "", "^", "", "$", "", "!", "", "|", "", `\`, "").Replace(w); w != "" {
			terms = append(terms, w)
		}
	}
	if len(terms) == 0 {
		return nil, nil
	}
	cmd := command(ctx, "fzf", "--filter="+strings.Join(terms, " "), "-i", "--delimiter=\t", "--nth=2")
	cmd.Stdin = bytes.NewReader(list)
	out, err := cmd.Output()
	if noMatch(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []string
	for line := range strings.Lines(string(out)) {
		id, _, _ := strings.Cut(line, "\t")
		ids = append(ids, id)
	}
	return ids, nil
}

// near: the letters of word appear close together inside one word of meta.
func near(meta, word string) bool {
	if strings.Contains(meta, word) {
		return true
	}
	want := []rune(word)
	for token := range strings.FieldsSeq(meta) {
		have := []rune(token)
		for start := range have {
			if have[start] != want[0] {
				continue
			}
			next := 0
			for i := start; i < len(have) && i-start < len(want)+2; i++ {
				if have[i] == want[next] {
					if next++; next == len(want) {
						return true
					}
				}
			}
		}
	}
	return false
}

// misspelt allows one wrong, missing, extra or swapped letter in longer words,
// which fzf does not.
func misspelt(meta, word string) bool {
	length := utf8.RuneCountInString(word)
	if length < 4 {
		return strings.Contains(meta, word)
	}
	want := []rune(word)
	for token := range strings.FieldsSeq(meta) {
		have := []rune(token)
		// the word may be the start of a longer one
		for _, n := range []int{length - 1, length, length + 1} {
			if oneEdit(want, have[:min(n, len(have))]) {
				return true
			}
		}
	}
	return false
}

func oneEdit(a, b []rune) bool {
	if len(a) < len(b) {
		a, b = b, a
	}
	if len(a)-len(b) > 1 {
		return false
	}
	i := 0
	for i < len(b) && a[i] == b[i] {
		i++
	}
	switch {
	case len(a) != len(b):
		return slices.Equal(a[i+1:], b[i:])
	case i == len(a):
		return true
	case slices.Equal(a[i+1:], b[i+1:]):
		return true
	}
	return i+1 < len(a) && a[i] == b[i+1] && a[i+1] == b[i] && slices.Equal(a[i+2:], b[i+2:])
}

// ripgrep finds the longest word in the search file; the other words and the
// freshness of the record are checked here.
func (u *userFile) ripgrep(parent context.Context, words []string, r *results) error {
	longest := slices.MaxFunc(words, func(a, b string) int { return len(a) - len(b) })
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	cmd := command(ctx, "rg", "--no-config", "--no-messages", "--no-line-number", "--no-filename", "-F", "-i", "-e", longest, "--", u.path)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	reader := bufio.NewReaderSize(out, 64<<10)
	found := 0
	for found < maxTextHits {
		line, err := reader.ReadString('\n')
		if hit, ok := u.textHit(strings.TrimSuffix(line, "\n"), words, longest); ok {
			r.add(hit)
			found++
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			cancel()
			cmd.Wait()
			return err
		}
	}
	full := found >= maxTextHits
	if full {
		cancel()
	}
	err = cmd.Wait()
	// exit code 2 with a missing file only means that nothing was saved yet
	if err != nil && !full && !noMatch(err) && parent.Err() == nil {
		if _, statErr := os.Stat(u.path); statErr == nil {
			return err
		}
	}
	return parent.Err()
}

func (u *userFile) textHit(record string, words []string, longest string) (Hit, bool) {
	fields := strings.Split(record, "\t")
	if len(fields) != 7 {
		return Hit{}, false
	}
	u.mu.RLock()
	e := u.live[fields[0]]
	u.mu.RUnlock()
	if e == nil || fields[1] != strconv.FormatUint(e.seq, 10) {
		return Hit{}, false
	}
	if !containsAll(strings.ToLower(strings.Join(fields[2:], " ")), words) {
		return Hit{}, false
	}
	for line := range strings.SplitSeq(fields[6], newline) {
		low := strings.ToLower(line)
		if at := strings.Index(low, longest); at >= 0 {
			return Hit{ID: fields[0], Field: "text", Line: excerpt(line, at)}, true
		}
	}
	// the longest word is elsewhere; show the first line with another word
	for line := range strings.SplitSeq(fields[6], newline) {
		low := strings.ToLower(line)
		if slices.ContainsFunc(words, func(w string) bool { return strings.Contains(low, w) }) {
			return Hit{ID: fields[0], Field: "text", Line: excerpt(line, 0)}, true
		}
	}
	return Hit{}, false
}

// excerpt cuts about 160 characters around byte position at.
func excerpt(line string, at int) string {
	runes := []rune(line)
	position := utf8.RuneCountInString(line[:min(at, len(line))])
	start := max(position-60, 0)
	end := min(start+160, len(runes))
	out := strings.TrimSpace(string(runes[start:end]))
	if start > 0 {
		out = "…" + out
	}
	if end < len(runes) {
		out += "…"
	}
	return out
}
