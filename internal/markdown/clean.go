package markdown

import (
	"regexp"
	"strings"
)

var (
	images     = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)
	linkTarget = regexp.MustCompile(`\]\(\s*<?\s*([a-zA-Z][a-zA-Z0-9+.\-]*):[^)]*\)`)
	reference  = regexp.MustCompile(`^\s*\[[^\]]+\]:\s*<?\s*([a-zA-Z][a-zA-Z0-9+.\-]*):`)
	tagStart   = regexp.MustCompile(`(^|[^\\])<([a-zA-Z/!?])`)
)

func allowed(scheme string) bool {
	switch strings.ToLower(scheme) {
	case "http", "https", "mailto":
		return true
	}
	return false
}

// Clean makes fetched Markdown safe to show: no raw HTML, no script links and no
// images loaded from other sites.
func Clean(text string) string {
	text = images.ReplaceAllString(strings.ReplaceAll(text, "\r\n", "\n"), "")
	var out []string
	fenced := false
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimLeft(line, "> \t"), "```") {
			fenced = !fenced
			out = append(out, line)
			continue
		}
		if !fenced {
			if m := reference.FindStringSubmatch(line); m != nil && !allowed(m[1]) {
				continue
			}
			line = cleanLine(line)
		}
		out = append(out, line)
	}
	return tidy(strings.Join(out, "\n"))
}

func cleanLine(line string) string {
	parts := strings.Split(line, "`")
	for i := range parts {
		// odd parts are inside backticks, unless the last backtick is unpaired
		if i%2 == 1 && i < len(parts)-1 {
			continue
		}
		parts[i] = linkTarget.ReplaceAllStringFunc(parts[i], func(link string) string {
			if allowed(linkTarget.FindStringSubmatch(link)[1]) {
				return link
			}
			return "]()"
		})
		// twice, because neighbouring matches share a character
		parts[i] = tagStart.ReplaceAllString(tagStart.ReplaceAllString(parts[i], `$1\<$2`), `$1\<$2`)
	}
	return strings.Join(parts, "`")
}
