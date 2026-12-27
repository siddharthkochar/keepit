package builtin

import (
	"context"
	"io"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"keepit/internal/markdown"
	"keepit/internal/plugins"
)

const maxComments = 200

func element(name string) func(*html.Node) bool {
	return func(n *html.Node) bool { return n.Data == name }
}

// slot finds the element with this slot inside n, without entering replies.
func slot(n *html.Node, name string) *html.Node {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode || c.Data == "shreddit-comment" {
			continue
		}
		if markdown.Attr(c, "slot") == name {
			return c
		}
		if found := slot(c, name); found != nil {
			return found
		}
	}
	return nil
}

func walk(n *html.Node, visit func(*html.Node)) {
	if n.Type == html.ElementNode {
		visit(n)
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walk(c, visit)
	}
}

// redditImage turns a preview address into the address of the original.
func redditImage(address string) (plugins.Media, bool) {
	u, err := url.Parse(address)
	if err != nil || (u.Host != "preview.redd.it" && u.Host != "i.redd.it") {
		return plugins.Media{}, false
	}
	name := path.Base(u.Path)
	if i := strings.LastIndex(name, "-v0-"); i >= 0 {
		name = name[i+4:]
	}
	return plugins.Media{Type: "image", URL: "https://i.redd.it/" + name, Name: name, Key: "redd:" + name}, true
}

// reddit reads the shreddit-post and shreddit-comment elements of a post page.
// Reddit often shows servers a browser check instead; that is reported and never
// worked around.
func reddit(_ context.Context, request plugins.Request, _ io.Writer) plugins.Result {
	root, base, err := document(request)
	if err != nil {
		return failed("The page could not be read.", false)
	}
	post := markdown.Find(root, element("shreddit-post"))
	if post == nil {
		if request.FromBrowser {
			return failed("No Reddit post was found on this page.", true)
		}
		return plugins.Result{NeedsBrowser: true, Permanent: true,
			Error: "Reddit does not give this page to servers. Open this page in your browser and click Save to KeepIt."}
	}
	result := plugins.Result{Title: markdown.Attr(post, "post-title")}
	var sections []string
	kind := markdown.Attr(post, "post-type")
	link := markdown.Link(base, markdown.Attr(post, "content-href"))
	if kind == "link" && link != "" {
		sections = append(sections, "["+link+"]("+link+")")
	}
	body := slot(post, "text-body")
	if body != nil {
		text, _ := markdown.FromNode(body, base)
		sections = append(sections, text)
	}

	seen := map[string]bool{}
	add := func(address string) {
		if m, ok := redditImage(address); ok && !seen[m.Key] {
			seen[m.Key] = true
			result.Media = append(result.Media, m)
		}
	}
	if kind == "video" {
		result.HasVideo = true
	} else {
		add(markdown.Attr(post, "content-href"))
		walk(post, func(n *html.Node) {
			if n.Data == "img" {
				add(markdown.Attr(n, "src"))
				add(markdown.Attr(n, "data-lazy-src"))
			}
		})
	}

	var comments []string
	walk(root, func(n *html.Node) {
		if n.Data != "shreddit-comment" || len(comments) >= maxComments {
			return
		}
		content := slot(n, "comment")
		if content == nil {
			return
		}
		text, _ := markdown.FromNode(content, base)
		if text == "" {
			return
		}
		depth, _ := strconv.Atoi(markdown.Attr(n, "depth"))
		entry := "**" + markdown.Attr(n, "author") + "**\n\n" + text
		if quote := strings.Repeat("> ", min(max(depth, 0), 8)); quote != "" {
			entry = quote + strings.ReplaceAll(entry, "\n", "\n"+quote)
		}
		comments = append(comments, entry)
	})
	if len(comments) > 0 {
		sections = append(sections, "## Comments", strings.Join(comments, "\n\n"))
	}
	result.Text = strings.TrimSpace(strings.Join(slices.DeleteFunc(sections, func(s string) bool { return s == "" }), "\n\n"))
	return result
}
