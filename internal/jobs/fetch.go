package jobs

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"keepit/internal/guard"
	"keepit/internal/plugins"
)

// UserAgent says who is asking; KeepIt does not pretend to be a browser.
const UserAgent = "Mozilla/5.0 (compatible; KeepIt/1.0)"

const (
	maxPage  = 10 << 20
	maxImage = 30 << 20
)

// failure is a reason to show the user.
type failure struct {
	message      string
	permanent    bool
	needsBrowser bool
}

func (f failure) Error() string { return f.message }

const openInBrowser = "Open this page in your browser and click Save to KeepIt."

var blockedByPrivate = failure{message: "This address is on a private network, so KeepIt does not fetch it.", permanent: true}

var errTooLarge = failure{message: "The file is too large.", permanent: true}

// get opens an address through the guarded proxy.
func (m *Manager) get(ctx context.Context, address string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, failure{message: "The address is not valid.", permanent: true}
	}
	request.Header.Set("User-Agent", UserAgent)
	request.Header.Set("Accept", "text/html,application/xhtml+xml,image/*,video/*,*/*;q=0.8")
	response, err := m.client.Do(request)
	if err != nil {
		if strings.Contains(err.Error(), guard.Refused) {
			return nil, blockedByPrivate
		}
		message, permanent := plugins.Reason(err.Error())
		return nil, failure{message: message, permanent: permanent}
	}
	if response.Header.Get(guard.BlockedHeader) != "" {
		response.Body.Close()
		return nil, blockedByPrivate
	}
	return response, nil
}

// save writes at most limit bytes of a response into a file.
func save(response *http.Response, target string, limit int64, progress func(float64)) error {
	if response.ContentLength > limit {
		return errTooLarge
	}
	file, err := os.Create(target)
	if err != nil {
		return err
	}
	defer file.Close()
	var source io.Reader = io.LimitReader(response.Body, limit+1)
	if progress != nil && response.ContentLength > 0 {
		source = &counting{source: source, total: response.ContentLength, progress: progress}
	}
	n, err := io.Copy(file, source)
	if err != nil {
		message, permanent := plugins.Reason(err.Error())
		return failure{message: message, permanent: permanent}
	}
	if n > limit {
		return errTooLarge
	}
	return file.Close()
}

type counting struct {
	source      io.Reader
	done, total int64
	progress    func(float64)
}

func (c *counting) Read(p []byte) (int, error) {
	n, err := c.source.Read(p)
	c.done += int64(n)
	c.progress(float64(c.done) / float64(c.total))
	return n, err
}

// download saves one media file to target.
func (m *Manager) download(ctx context.Context, address, target string, limit int64, progress func(float64)) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	response, err := m.get(ctx, address)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		message, permanent := plugins.Reason("HTTP Error " + response.Status)
		return failure{message: message, permanent: permanent}
	}
	return save(response, target, limit, progress)
}

// Signs of a page that checks for a real browser. KeepIt does not try to pass it.
var challenges = []string{"_cf_chl_opt", "<title>Just a moment...</title>", "<title>Attention Required! | Cloudflare",
	"js_challenge", "<title>Reddit - Please wait for verification", "px-captcha"}

type page struct {
	// media is set instead of a file when the address is a picture, video or PDF itself.
	media *plugins.Media
}

// fetchPage saves the HTML of an address into target.
func (m *Manager) fetchPage(ctx context.Context, address, target string) (page, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	var result page
	response, err := m.get(ctx, address)
	if err != nil {
		return result, err
	}
	defer response.Body.Close()
	switch status := response.StatusCode; {
	case status == http.StatusForbidden || status == http.StatusTooManyRequests || status == http.StatusUnavailableForLegalReasons || status == http.StatusServiceUnavailable:
		return result, failure{message: openInBrowser, permanent: true, needsBrowser: true}
	case status == http.StatusNotFound || status == http.StatusGone:
		return result, failure{message: "The page does not exist.", permanent: true}
	case status >= 400:
		return result, failure{message: "The site answered with an error (" + response.Status + ")."}
	}
	contentType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	kind := ""
	switch {
	case strings.HasPrefix(contentType, "image/"):
		kind = "image"
	case strings.HasPrefix(contentType, "video/"):
		kind = "video"
	case contentType == "application/pdf":
		kind = "file"
	case contentType != "" && !strings.Contains(contentType, "html") && !strings.HasPrefix(contentType, "text/"):
		return result, failure{message: "This kind of page cannot be saved.", permanent: true}
	}
	if kind != "" {
		name := path.Base(response.Request.URL.Path)
		result.media = &plugins.Media{Type: kind, URL: response.Request.URL.String(), Name: name}
		return result, nil
	}
	if err := save(response, target, maxPage, nil); err != nil {
		return result, err
	}
	head, err := os.ReadFile(target)
	if err != nil {
		return result, err
	}
	head = head[:min(len(head), 100<<10)]
	for _, sign := range challenges {
		if bytes.Contains(head, []byte(sign)) {
			return result, failure{message: openInBrowser, permanent: true, needsBrowser: true}
		}
	}
	return result, nil
}

func asFailure(err error) (failure, bool) {
	var f failure
	ok := errors.As(err, &f)
	return f, ok
}
