package markdown

import (
	"net/url"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestFromHTMLAndClean(t *testing.T) {
	page := `<div><h2>Title</h2><p>Some <b>bold</b> and <a href="/x">a link</a>, <a href="javascript:alert(1)">bad</a>.</p>
	<ul><li>one</li><li>two</li></ul><pre><code>a &lt;b&gt;
  c</code></pre><p>&lt;script&gt;alert(1)&lt;/script&gt;</p><script>evil()</script><img src="/p.png"></div>`
	root, err := html.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	base, _ := url.Parse("https://site.example/a/b")
	text, found := FromNode(root, base)
	text = Clean(text)
	for _, want := range []string{"## Title", "Some **bold** and [a link](https://site.example/x), bad.", "- one\n- two", "```\na <b>\n  c\n```", `\<script>alert(1)\</script>`} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "evil") || strings.Contains(text, "javascript") {
		t.Error("unsafe:", text)
	}
	if len(found) != 1 || found[0] != "https://site.example/p.png" {
		t.Error(found)
	}
}

func TestCleanMarkdown(t *testing.T) {
	got := Clean("![x](https://t.example/i.png) hi [a](JavaScript:x) [b](https://ok.example) <img src=x> <<b>\n[r]: data:text/html,x\n`<kept>`")
	for _, bad := range []string{"![", "JavaScript", "data:", " <img", "<<b"} {
		if strings.Contains(got, bad) {
			t.Errorf("%q left in %q", bad, got)
		}
	}
	for _, good := range []string{"[b](https://ok.example)", "`<kept>`"} {
		if !strings.Contains(got, good) {
			t.Errorf("%q lost in %q", good, got)
		}
	}
}
