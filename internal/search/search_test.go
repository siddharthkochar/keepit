package search

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"keepit/internal/store"
)

const (
	ann = "01JAAAAAAAAAAAAAAAAAAAAAAA"
	bob = "01JBBBBBBBBBBBBBBBBBBBBBBB"
)

func open(t testing.TB) *Index {
	x, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func put(t testing.TB, x *Index, user string, d Doc) {
	if err := x.Put(user, d); err != nil {
		t.Fatal(err)
	}
}

func find(t *testing.T, x *Index, user, query string) string {
	t.Helper()
	hits, err := x.Search(context.Background(), user, query)
	if err != nil {
		t.Fatal(query, err)
	}
	var out []string
	for _, h := range hits {
		out = append(out, h.ID+":"+h.Field)
	}
	return strings.Join(out, " ")
}

func sample(t *testing.T) *Index {
	x := open(t)
	put(t, x, ann, Doc{ID: "1", Title: "Kubernetes on a Raspberry Pi", Tags: []string{"homelab"}, Site: "example.com", Text: "first line\nrun --privileged here"})
	put(t, x, ann, Doc{ID: "2", Title: "Bread recipe", Tags: []string{"food"}, Text: "nothing about kubernetes, or is it\nuse -v for verbose"})
	put(t, x, ann, Doc{ID: "3", Title: "Holiday", Files: []string{"kubernetes-notes.pdf"}})
	put(t, x, bob, Doc{ID: "4", Title: "Secret kubernetes of Bob", Text: "--privileged"})
	return x
}

func TestOrderTyposDashesAndUsers(t *testing.T) {
	x := sample(t)
	for query, want := range map[string]string{
		"kubernetes":          "1:title 3:file 2:text",
		"kubrnetes":           "1:title", // letter left out (fzf)
		"kubernetse":          "1:title", // letters swapped
		"raspberri":           "1:title", // wrong letter
		"homelab":             "1:tag",
		"--privileged":        "1:text",
		"-v":                  "2:text",
		"recipe verbose":      "2:text",
		"--filter=x":          "",
		"zzzzqqq":             "",
		"kubernetes pi bread": "",
	} {
		if got := find(t, x, ann, query); got != want {
			t.Errorf("%q: got %q want %q", query, got, want)
		}
	}
	for _, operators := range []string{"!bread", "'^bread$ |", `"; rm -rf /`, "$(id)", "-"} {
		find(t, x, ann, operators) // fzf and rg syntax must not make a search fail
	}
	if got := find(t, x, bob, "bread"); got != "" {
		t.Error("another user's item found:", got)
	}
}

func TestUpdatesRemovalAndReload(t *testing.T) {
	x := sample(t)
	put(t, x, ann, Doc{ID: "2", Title: "Soup", Text: "leek"})
	if err := x.Remove(ann, "1"); err != nil {
		t.Fatal(err)
	}
	// a crash can leave half a line at the end
	path := x.dir + "/" + ann + ".tsv"
	file, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	file.WriteString("9\t99\thalf")
	file.Close()

	again, _ := Open(x.dir)
	if err := again.Warm(); err != nil {
		t.Fatal(err)
	}
	put(t, again, ann, Doc{ID: "5", Title: "After the crash"})
	for query, want := range map[string]string{"bread": "", "soup": "2:title", "leek": "2:text", "privileged": "", "crash": "5:title", "half": ""} {
		if got := find(t, again, ann, query); got != want {
			t.Errorf("%q: got %q want %q", query, got, want)
		}
	}
	for i := range 500 {
		put(t, again, ann, Doc{ID: "5", Title: fmt.Sprint("rewrite ", i)})
	}
	content, _ := os.ReadFile(path)
	if lines := strings.Count(string(content), "\n"); lines > 300 {
		t.Error("not compacted:", lines)
	}
	if got := find(t, again, ann, "soup"); got != "2:title" {
		t.Error("lost by compaction:", got)
	}
}

func TestCancelStopsSearch(t *testing.T) {
	x := sample(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := x.Search(ctx, ann, "kubernetes"); err == nil {
		t.Error("a cancelled search finished")
	}
}

var vocabulary = strings.Fields(`server python garden recipe market docker kubernetes linux network router video photo travel
	finance health running music guitar camera design kitchen window battery solar engine history science space ocean river`)

func words(r *rand.Rand, n int) string {
	out := make([]string, n)
	for i := range out {
		out[i] = vocabulary[r.IntN(len(vocabulary))] + fmt.Sprint(r.IntN(50))
	}
	return strings.Join(out, " ")
}

// TestSpeed10000 is the search target: 10,000 items, each query under 200 ms here.
func TestSpeed10000(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	x := open(t)
	r := rand.New(rand.NewPCG(1, 2))
	var b strings.Builder
	for i := range 10_000 {
		d := Doc{ID: store.NewID(), Title: words(r, 6), Tags: []string{vocabulary[r.IntN(len(vocabulary))]}, Site: "example.com"}
		text := strings.Builder{}
		for range 20 {
			text.WriteString("the " + words(r, 12) + ".\n")
		}
		d.Text = text.String()
		if i == 5000 {
			d.Text += "unmistakable marker"
		}
		b.WriteString(d.ID + "\t" + fmt.Sprint(i+1) + "\t" + strings.Join(d.fields(), "\t") + "\n")
	}
	if err := os.WriteFile(x.dir+"/"+ann+".tsv", []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	if err := x.Warm(); err != nil {
		t.Fatal(err)
	}
	t.Logf("file %d MB, warm %v", b.Len()>>20, time.Since(started))
	queries := []string{"kubernetes7", "unmistakable", "docker linux", "the", "recpie", "nothingmatchesthis", "solar3 engine9", "a"}
	times := map[string]time.Duration{}
	for _, q := range queries {
		started := time.Now()
		hits, err := x.Search(context.Background(), ann, q)
		if err != nil {
			t.Fatal(err)
		}
		times[q] = time.Since(started)
		t.Logf("%-20q %6d hits %v", q, len(hits), times[q])
	}
	slowest := slices.Max(slices.Collect(func(yield func(time.Duration) bool) {
		for _, d := range times {
			yield(d)
		}
	}))
	if slowest > 200*time.Millisecond && !raceEnabled {
		t.Error("slower than the target:", slowest)
	}
}
