package store

import (
	"errors"
	"net/url"
	"strings"
)

var ErrBadURL = errors.New("Only web addresses starting with http or https can be saved.")

// ParseURL accepts an http or https address with a host and nothing that could
// be read as a program option.
func ParseURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) > 4096 || strings.ContainsAny(raw, " \t\r\n\x00") {
		return nil, ErrBadURL
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || strings.HasPrefix(u.Hostname(), "-") {
		return nil, ErrBadURL
	}
	return u, nil
}

// Site is the host name without "www." and the like.
func Site(u *url.URL) string {
	host := strings.ToLower(u.Hostname())
	for _, prefix := range []string{"www.", "m.", "mobile.", "old."} {
		if rest, ok := strings.CutPrefix(host, prefix); ok && strings.Contains(rest, ".") {
			host = rest
		}
	}
	if host == "twitter.com" {
		return "x.com"
	}
	return host
}

// URLKey is equal for two addresses of the same page.
func URLKey(u *url.URL) string {
	host, path, query := Site(u), strings.TrimRight(u.EscapedPath(), "/"), u.Query()
	for name := range query {
		if strings.HasPrefix(name, "utm_") || name == "fbclid" || name == "gclid" || name == "igsh" || name == "ref_src" {
			query.Del(name)
		}
	}
	switch {
	case host == "youtu.be" && path != "":
		host, path, query = "youtube.com", "/watch", url.Values{"v": {path[1:]}}
	case host == "youtube.com":
		query.Del("si")
		query.Del("feature")
		query.Del("t")
		if id, ok := strings.CutPrefix(path, "/shorts/"); ok {
			path, query = "/watch", url.Values{"v": {id}}
		}
	case host == "x.com" && strings.Contains(path, "/status/"):
		query = url.Values{}
		path = strings.ToLower(path)
	case host == "reddit.com" && strings.Contains(path, "/comments/"):
		query = url.Values{}
		// /r/sub/comments/id/slug: the slug may differ
		if parts := strings.Split(path, "/"); len(parts) > 5 {
			path = strings.Join(parts[:5], "/")
		}
		path = strings.ToLower(path)
	}
	key := host
	if port := u.Port(); port != "" {
		key += ":" + port
	}
	key += path
	if encoded := query.Encode(); encoded != "" {
		key += "?" + encoded
	}
	return key
}
