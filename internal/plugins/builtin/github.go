package builtin

import (
	"context"
	"io"
	"net/url"
	"strings"

	"golang.org/x/net/html"

	"keepit/internal/markdown"
	"keepit/internal/plugins"
)

const maxReadmeImages = 20

func meta(root *html.Node, property string) string {
	n := markdown.Find(root, func(n *html.Node) bool { return n.Data == "meta" && markdown.Attr(n, "property") == property })
	if n == nil {
		return ""
	}
	return markdown.Attr(n, "content")
}

func badge(address string) bool {
	u, err := url.Parse(address)
	if err != nil {
		return true
	}
	return strings.Contains(u.Host, "shields.io") || strings.Contains(address, "badge") || strings.HasSuffix(u.Path, ".svg")
}

// github reads the description and the rendered readme (or first post) of a page.
func github(_ context.Context, request plugins.Request, _ io.Writer) plugins.Result {
	root, base, err := document(request)
	if err != nil {
		return failed("The page could not be read.", false)
	}
	// relative links in a readme start at the repository's file view
	if parts := strings.Split(strings.Trim(base.Path, "/"), "/"); len(parts) == 2 {
		base = base.ResolveReference(&url.URL{Path: "/" + parts[0] + "/" + parts[1] + "/blob/HEAD/"})
	}
	result := plugins.Result{Title: strings.TrimPrefix(meta(root, "og:title"), "GitHub - ")}
	description := meta(root, "og:description")
	body := markdown.Find(root, func(n *html.Node) bool {
		return strings.Contains(" "+markdown.Attr(n, "class")+" ", " markdown-body ")
	})
	if body == nil {
		result.Text = description
		return result
	}
	text, images := markdown.FromNode(body, base)
	result.Text = strings.TrimSpace(description + "\n\n" + text)
	for _, address := range images {
		if !badge(address) && len(result.Media) < maxReadmeImages {
			result.Media = append(result.Media, plugins.Media{Type: "image", URL: address})
		}
	}
	return result
}
