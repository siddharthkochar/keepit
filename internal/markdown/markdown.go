// Package markdown turns HTML into Markdown and makes fetched text safe to show.
package markdown

import (
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type writer struct {
	b      strings.Builder
	base   *url.URL
	images []string
}

// FromNode converts one element. Images are not written into the text; their
// addresses are returned separately because they are saved as media.
func FromNode(n *html.Node, base *url.URL) (string, []string) {
	w := &writer{base: base}
	w.children(n)
	return tidy(w.b.String()), w.images
}

func tidy(s string) string {
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	blank, fenced := true, false
	for _, line := range lines {
		if strings.HasPrefix(strings.TrimLeft(line, "> "), "```") {
			fenced = !fenced
		}
		if !fenced {
			line = strings.TrimRight(line, " \t")
		}
		empty := strings.Trim(line, "> ") == ""
		if empty && blank && !fenced {
			continue
		}
		blank = empty
		out = append(out, line)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func Attr(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val
		}
	}
	return ""
}

// Find returns the first element (depth first) that matches.
func Find(n *html.Node, match func(*html.Node) bool) *html.Node {
	if n.Type == html.ElementNode && match(n) {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := Find(c, match); found != nil {
			return found
		}
	}
	return nil
}

// Link returns an absolute http(s) or mailto address, or "".
func Link(base *url.URL, href string) string {
	u, err := url.Parse(strings.TrimSpace(href))
	if err != nil || href == "" {
		return ""
	}
	if base != nil {
		u = base.ResolveReference(u)
	}
	if u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "mailto" {
		return ""
	}
	return strings.NewReplacer("(", "%28", ")", "%29", " ", "%20").Replace(u.String())
}

func (w *writer) children(n *html.Node) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		w.node(c)
	}
}

func (w *writer) inner(n *html.Node) string {
	sub := &writer{base: w.base}
	sub.children(n)
	w.images = append(w.images, sub.images...)
	return tidy(sub.b.String())
}

func (w *writer) block(s string) {
	if s != "" {
		w.b.WriteString("\n\n" + s + "\n\n")
	}
}

func (w *writer) wrap(n *html.Node, mark string) {
	if s := w.inner(n); s != "" {
		w.space(n.PrevSibling)
		w.b.WriteString(mark + s + mark)
		w.space(n.NextSibling)
	}
}

// space keeps the blank that HTML had inside or next to an inline element.
func (w *writer) space(sibling *html.Node) {
	if sibling != nil && sibling.Type == html.TextNode && strings.TrimSpace(sibling.Data) == "" {
		w.b.WriteString(" ")
	}
}

func (w *writer) text(s string) {
	collapsed := strings.Join(strings.Fields(s), " ")
	current := w.b.String()
	spaceBefore := s != "" && strings.TrimLeft(s, " \t\r\n") != s
	if spaceBefore && current != "" && !strings.HasSuffix(current, " ") && !strings.HasSuffix(current, "\n") {
		w.b.WriteString(" ")
	}
	w.b.WriteString(collapsed)
	if collapsed != "" && strings.TrimRight(s, " \t\r\n") != s {
		w.b.WriteString(" ")
	}
}

func rawText(n *html.Node) string {
	if n.Type == html.TextNode {
		return n.Data
	}
	if n.DataAtom == atom.Br {
		return "\n"
	}
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		b.WriteString(rawText(c))
	}
	return b.String()
}

func (w *writer) node(n *html.Node) {
	if n.Type == html.TextNode {
		w.text(n.Data)
		return
	}
	if n.Type != html.ElementNode {
		return
	}
	switch n.DataAtom {
	case atom.Script, atom.Style, atom.Noscript, atom.Template, atom.Button, atom.Nav, atom.Form, atom.Iframe, atom.Svg:
	case atom.Br:
		w.b.WriteString("\n")
	case atom.Hr:
		w.block("---")
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		if s := w.inner(n); s != "" {
			level, _ := strconv.Atoi(n.Data[1:])
			w.block(strings.Repeat("#", level) + " " + strings.ReplaceAll(s, "\n", " "))
		}
	case atom.P, atom.Div, atom.Section, atom.Article, atom.Figure, atom.Figcaption:
		w.block(w.inner(n))
	case atom.Strong, atom.B:
		w.wrap(n, "**")
	case atom.Em, atom.I:
		w.wrap(n, "*")
	case atom.Code:
		if s := strings.TrimSpace(rawText(n)); s != "" {
			w.b.WriteString("`" + strings.ReplaceAll(s, "`", "'") + "`")
		}
	case atom.Pre:
		w.block("```\n" + strings.Trim(strings.ReplaceAll(rawText(n), "```", "'''"), "\n") + "\n```")
	case atom.Blockquote:
		if s := w.inner(n); s != "" {
			w.block("> " + strings.ReplaceAll(s, "\n", "\n> "))
		}
	case atom.A:
		label, target := strings.ReplaceAll(w.inner(n), "\n", " "), Link(w.base, Attr(n, "href"))
		switch {
		case label == "":
		case target == "" || strings.HasPrefix(Attr(n, "href"), "#"):
			w.text(label)
		default:
			w.space(n.PrevSibling)
			w.b.WriteString("[" + label + "](" + target + ")")
			w.space(n.NextSibling)
		}
	case atom.Img:
		source := Attr(n, "data-canonical-src")
		if source == "" {
			source = Attr(n, "src")
		}
		if target := Link(w.base, source); target != "" {
			w.images = append(w.images, target)
		}
	case atom.Ul, atom.Ol:
		w.list(n)
	case atom.Table:
		w.table(n)
	default:
		w.children(n)
	}
}

func (w *writer) list(n *html.Node) {
	var items []string
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.DataAtom != atom.Li {
			continue
		}
		s := w.inner(c)
		if s == "" {
			continue
		}
		marker := "- "
		if n.DataAtom == atom.Ol {
			marker = strconv.Itoa(len(items)+1) + ". "
		}
		s = strings.ReplaceAll(s, "\n\n", "\n")
		items = append(items, marker+strings.ReplaceAll(s, "\n", "\n  "))
	}
	w.block(strings.Join(items, "\n"))
}

func (w *writer) table(n *html.Node) {
	var rows []string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.DataAtom != atom.Tr {
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}
			return
		}
		var cells []string
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.DataAtom == atom.Td || c.DataAtom == atom.Th {
				cells = append(cells, strings.NewReplacer("\n", " ", "|", "\\|").Replace(w.inner(c)))
			}
		}
		if len(cells) == 0 {
			return
		}
		rows = append(rows, "| "+strings.Join(cells, " | ")+" |")
		if len(rows) == 1 {
			rows = append(rows, "|"+strings.Repeat(" --- |", len(cells)))
		}
	}
	walk(n)
	w.block(strings.Join(rows, "\n"))
}
