package jobs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"keepit/internal/markdown"
	"keepit/internal/media"
	"keepit/internal/plugins"
	"keepit/internal/store"
	"keepit/internal/tags"
	"keepit/internal/uploads"
)

const maxImages = 30

// outcome of one attempt at one part.
type outcome struct {
	state        string // done or none; failures are errors
	message      string
	wantImages   []plugins.Media
	wantVideo    bool
	videoFiles   []plugins.Media // video files the server can fetch itself
	needsBrowser bool
}

func (m *Manager) execute(ctx, queue context.Context, j job) error {
	it, err := m.Store.Get(j.user, j.item)
	if errors.Is(err, store.ErrNotFound) {
		return m.finishRow(j, -1, 0)
	}
	if err != nil {
		// the drive is away, say: try again later without using up an attempt
		return errors.Join(err, m.finishRow(j, time.Minute, j.attempts-1))
	}
	if j.attempts > maxAttempts {
		return m.conclude(j, outcome{}, failure{message: "It was interrupted too many times.", permanent: true})
	}
	if it, err = m.setPart(j, store.Running, ""); err != nil {
		return err
	}
	result, err := m.runPart(ctx, it, j)
	if ctx.Err() != nil {
		if queue.Err() != nil { // the program is stopping
			_, stateErr := m.setPart(j, store.Waiting, "")
			return errors.Join(stateErr, m.finishRow(j, 0, j.attempts-1))
		}
		return nil // the item was deleted
	}
	if errors.Is(err, store.ErrNoDrive) {
		return errors.Join(err, m.finishRow(j, time.Minute, j.attempts-1))
	}
	return m.conclude(j, result, err)
}

func (m *Manager) setPart(j job, state, message string) (*store.Item, error) {
	return m.Store.Update(j.user, j.item, func(it *store.Item) error {
		it.SetPart(j.part, state, message)
		return nil
	})
}

// conclude records the result, queues a retry or what comes next.
func (m *Manager) conclude(j job, result outcome, err error) error {
	if err != nil {
		reason, known := asFailure(err)
		if !known {
			log.Printf("%s of item %s: %v", j.part, j.item, err)
			reason.message, reason.permanent = plugins.Reason(err.Error())
		}
		if !reason.permanent && j.attempts < maxAttempts {
			_, stateErr := m.setPart(j, store.Waiting, reason.message+" Trying again soon.")
			return errors.Join(stateErr, m.finishRow(j, m.Delays[min(j.attempts, len(m.Delays))-1], j.attempts))
		}
		result.state, result.message = store.Failed, reason.message
		result.needsBrowser = result.needsBrowser || reason.needsBrowser
	}
	_, updateErr := m.Store.Update(j.user, j.item, func(it *store.Item) error {
		it.SetPart(j.part, result.state, result.message)
		if j.part == Text && result.needsBrowser {
			it.State.NeedsBrowser = true
		}
		return nil
	})
	if updateErr != nil {
		return errors.Join(updateErr, m.finishRow(j, -1, 0))
	}
	defer m.cleanUp(j)
	if err := m.finishRow(j, -1, 0); err != nil {
		return err
	}
	switch j.part {
	case Text:
		return m.queueNext(j, result, err != nil)
	case Images, Video:
		return m.queueTags(j)
	}
	m.Events.Publish(j.user, "tags", struct{}{})
	return nil
}

// queueNext adds the pictures and video once the text job knows what there is.
func (m *Manager) queueNext(j job, result outcome, textFailed bool) error {
	wanted := func(part string) bool { return slices.Contains(j.payload.Want, part) }
	u, err := m.address(j)
	if err != nil {
		return err
	}
	plugin, _ := m.Plugins.For(store.Site(u), Text)
	for _, part := range []string{Images, Video} {
		if !wanted(part) {
			continue
		}
		next := Payload{Want: j.payload.Want}
		needed := false
		if part == Images {
			next.Media, needed = result.wantImages, len(result.wantImages) > 0
		} else {
			next.Media = result.videoFiles
			needed = result.wantVideo || len(next.Media) > 0 || plugin.AlwaysVideo || (textFailed && plugin.VideoOnFailure)
		}
		state := store.None
		if needed {
			state = store.Waiting
		}
		_, err := m.Store.Update(j.user, j.item, func(it *store.Item) error {
			it.SetPart(part, state, "")
			return nil
		})
		if err != nil {
			return err
		}
		if needed {
			if err := m.enqueue(j.user, j.item, part, next); err != nil {
				return err
			}
		}
	}
	return m.queueTags(j)
}

func (m *Manager) queueTags(j job) error {
	if !slices.Contains(j.payload.Want, Tags) {
		return nil
	}
	pending, err := m.pending(j.item, j.id, Text, Images, Video)
	if err != nil || pending {
		return err
	}
	return m.enqueue(j.user, j.item, Tags, Payload{})
}

func (m *Manager) address(j job) (*url.URL, error) {
	it, err := m.Store.Get(j.user, j.item)
	if err != nil {
		return nil, err
	}
	return store.ParseURL(it.URL)
}

func (m *Manager) runPart(ctx context.Context, it *store.Item, j job) (outcome, error) {
	if j.part == Tags {
		return m.runTags(ctx, it)
	}
	u, err := store.ParseURL(it.URL)
	if err != nil {
		return outcome{}, failure{message: err.Error(), permanent: true}
	}
	work, err := m.Store.TempDir(j.user)
	if err != nil {
		return outcome{}, err
	}
	defer os.RemoveAll(work)
	switch j.part {
	case Text:
		return m.runText(ctx, u, j, work)
	case Images:
		return m.runImages(ctx, u, j, work)
	default:
		return m.runVideo(ctx, it, u, j, work)
	}
}

func (m *Manager) request(address, want, work string) (plugins.Request, int64, error) {
	settings, err := m.Accounts.Settings()
	if err != nil {
		return plugins.Request{}, 0, err
	}
	maxMB := settings.Video.MaxMB
	// while yt-dlp joins picture and sound both are on the disk twice
	limit := int64(maxMB)<<20*5/2 + 50<<20
	return plugins.Request{URL: address, Want: want, OutDir: work, Proxy: m.Proxy.String(),
		MaxHeight: settings.Video.MaxHeight, MaxMB: maxMB, Tools: m.Tools.Paths()}, limit, nil
}

// extract runs the text plugin of the site on the page.
func (m *Manager) extract(ctx context.Context, u *url.URL, j job, work string) (plugins.Result, *plugins.Media, error) {
	var none plugins.Result
	plugin, ok := m.Plugins.For(store.Site(u), Text)
	if !ok {
		return none, nil, failure{message: "No plugin can read this site.", permanent: true}
	}
	request, limit, err := m.request(u.String(), Text, work)
	if err != nil {
		return none, nil, err
	}
	if plugin.HTML {
		target := filepath.Join(work, "page.html")
		if j.payload.Clip != "" {
			if err := copyFile(j.payload.Clip, target); err != nil {
				return none, nil, failure{message: "The page sent by the browser is gone. Click Save to KeepIt again.", permanent: true}
			}
			request.FromBrowser = true
		} else {
			fetched, err := m.fetchPage(ctx, u.String(), target)
			if err != nil || fetched.media != nil {
				return none, fetched.media, err
			}
		}
		request.HTMLFile = target
	}
	result, err := m.run(ctx, plugin, request, limit, nil)
	return result, nil, err
}

// run starts a plugin and turns what it reports into a failure.
func (m *Manager) run(ctx context.Context, plugin plugins.Manifest, request plugins.Request, limit int64, progress func(float64)) (plugins.Result, error) {
	result, err := m.Runner.Run(ctx, plugin, request, limit, progress)
	if (err != nil || result.Error != "") && ctx.Err() == nil {
		for name := range plugins.Downloaders {
			m.Tools.Verify(ctx, name)
		}
	}
	switch {
	case errors.Is(err, plugins.ErrTooBig):
		return result, failure{message: fmt.Sprintf("The video is larger than the %d MB limit.", request.MaxMB), permanent: true}
	case errors.Is(err, plugins.ErrTimeout):
		return result, failure{message: plugins.ErrTimeout.Error()}
	case err != nil:
		log.Printf("plugin %s: %v", plugin.Name, err)
		if result.Error == "" {
			result.Error = "The download failed."
		}
	}
	if result.Error != "" {
		return result, failure{message: result.Error, permanent: result.Permanent, needsBrowser: result.NeedsBrowser}
	}
	return result, nil
}

func copyFile(from, to string) error {
	source, err := os.Open(from)
	if err != nil {
		return err
	}
	defer source.Close()
	target, err := os.Create(to)
	if err != nil {
		return err
	}
	_, err = io.Copy(target, source)
	return errors.Join(err, target.Close())
}

func (m *Manager) runText(ctx context.Context, u *url.URL, j job, work string) (outcome, error) {
	result, direct, err := m.extract(ctx, u, j, work)
	if direct != nil {
		return m.applyDirect(j, *direct)
	}
	title := result.Title
	if title == "" {
		title = j.payload.Title // what the browser showed
	}
	out := outcome{state: store.Done, wantVideo: result.HasVideo, needsBrowser: result.NeedsBrowser}
	for _, found := range result.Media {
		if found.Type == "image" && found.URL != "" && len(out.wantImages) < maxImages {
			out.wantImages = append(out.wantImages, found)
		}
	}
	if err != nil {
		// a page that only shows in a browser still has the title it was sent with
		if j.payload.Title != "" {
			if applyErr := m.applyText(j, j.payload.Title, ""); applyErr != nil {
				return out, applyErr
			}
		}
		return out, err
	}
	text := markdown.Clean(result.Text)
	if err := m.applyText(j, title, text); err != nil {
		return out, err
	}
	switch {
	case result.NeedsBrowser:
		out.state, out.message = store.Failed, "Only partly saved. "+openInBrowser
	case text == "" && title == "":
		return out, failure{message: "No text was found on this page.", permanent: true}
	case text == "":
		out.state = store.None
	}
	return out, nil
}

// applyText puts fetched words into the item, never over the user's own.
func (m *Manager) applyText(j job, title, text string) error {
	_, err := m.Store.Update(j.user, j.item, func(it *store.Item) error {
		it.ApplyText(title, text, j.payload.Keep)
		if j.payload.Clip != "" || text != "" {
			it.State.NeedsBrowser = false
		}
		if text == "" {
			return nil
		}
		original := filepath.Join(it.Dir(), "original.md")
		if _, err := os.Stat(original); errors.Is(err, fs.ErrNotExist) {
			return store.WriteAtomic(original, []byte(text+"\n"))
		}
		return nil
	})
	return err
}

// applyDirect handles an address that is a picture, video or PDF itself.
func (m *Manager) applyDirect(j job, found plugins.Media) (outcome, error) {
	_, err := m.Store.Update(j.user, j.item, func(it *store.Item) error {
		it.ApplyText(found.Name, "", true)
		return nil
	})
	out := outcome{state: store.None}
	if found.Type == "video" {
		out.videoFiles = []plugins.Media{found}
	} else {
		out.wantImages = []plugins.Media{found}
	}
	return out, err
}

// mediaKey names the source of a file, without the parts of an address that
// change from one visit to the next.
func mediaKey(found plugins.Media) string {
	if found.Key != "" {
		return found.Key
	}
	u, err := url.Parse(found.URL)
	if err != nil {
		return found.URL
	}
	u.Fragment = ""
	switch strings.ToLower(path.Ext(u.Path)) {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".avif":
		u.RawQuery = ""
	}
	if u.Host == "pbs.twimg.com" {
		u.RawQuery = ""
	}
	return "img:" + u.Host + u.Path + "?" + u.RawQuery
}

// keep adds a fetched file to the item unless it is there or was removed.
func (m *Manager) keep(j job, file media.Prepared) error {
	room, err := m.Uploads.Room(j.user)
	if err != nil {
		return err
	}
	_, err = m.Store.Update(j.user, j.item, func(it *store.Item) error {
		if it.Has(file.Key, file.Hash) {
			return nil
		}
		if file.Size > room {
			return failure{message: uploads.ErrFull.Error(), permanent: true}
		}
		return file.MoveInto(it)
	})
	return err
}

func tiny(p media.Prepared) bool { return p.Width > 0 && p.Width < 100 && p.Height < 100 }

func (m *Manager) runImages(ctx context.Context, u *url.URL, j job, work string) (outcome, error) {
	wanted := j.payload.Media
	if len(wanted) == 0 {
		result, direct, err := m.extract(ctx, u, j, work)
		if err != nil {
			return outcome{}, err
		}
		if direct != nil {
			result.Media = []plugins.Media{*direct}
		}
		for _, found := range result.Media {
			if found.Type != "video" && found.URL != "" && len(wanted) < maxImages {
				wanted = append(wanted, found)
			}
		}
	}
	saved, failed := 0, 0
	var lastError error
	report := m.reporter(j)
	for i, found := range wanted {
		it, err := m.Store.Get(j.user, j.item)
		if err != nil {
			return outcome{}, err
		}
		key := mediaKey(found)
		if it.Has(key, "") {
			saved++
			continue
		}
		target := filepath.Join(work, fmt.Sprintf("image-%d", i))
		if err := m.download(ctx, found.URL, target, maxImage, nil); err != nil {
			failed, lastError = failed+1, err
			continue
		}
		name := found.Name
		if name == "" {
			if parsed, err := url.Parse(found.URL); err == nil {
				name = path.Base(parsed.Path)
			}
		}
		file, err := media.Prepare(ctx, target, name, key)
		if err != nil {
			return outcome{}, err
		}
		// an icon or a tracking dot, or not a picture at all
		if (found.Type == "image" && (file.Type != "image" || tiny(file))) && len(wanted) > 1 {
			continue
		}
		if err := m.keep(j, file); err != nil {
			return outcome{}, err
		}
		saved++
		report(float64(i+1) / float64(len(wanted)))
	}
	switch {
	case failed > 0 && saved == 0:
		return outcome{}, lastError
	case failed > 0:
		return outcome{state: store.Done, message: fmt.Sprintf("%d of %d pictures could not be saved.", failed, len(wanted))}, nil
	case saved == 0:
		return outcome{state: store.None}, nil
	}
	return outcome{state: store.Done}, nil
}

func (m *Manager) runVideo(ctx context.Context, it *store.Item, u *url.URL, j job, work string) (outcome, error) {
	key := "video:" + store.URLKey(u)
	if it.Has(key, "") {
		for _, kept := range it.Media {
			if kept.Key == key {
				return outcome{state: store.Done}, nil
			}
		}
		return outcome{state: store.None, message: "You removed the video."}, nil
	}
	request, limit, err := m.request(u.String(), Video, work)
	if err != nil {
		return outcome{}, err
	}
	var target, name string
	if len(j.payload.Media) > 0 {
		target, name = filepath.Join(work, "video"), path.Base(u.Path)
		if err := m.download(ctx, j.payload.Media[0].URL, target, int64(request.MaxMB)<<20, m.reporter(j)); err != nil {
			return outcome{}, err
		}
	} else {
		plugin, ok := m.Plugins.For(store.Site(u), Video)
		if !ok {
			return outcome{state: store.None}, nil
		}
		result, err := m.run(ctx, plugin, request, limit, m.reporter(j))
		if err != nil {
			return outcome{}, err
		}
		i := slices.IndexFunc(result.Media, func(found plugins.Media) bool { return found.Type == "video" && found.File != "" })
		if i < 0 {
			return outcome{state: store.None}, nil
		}
		// a plugin may only hand over files from its own working folder
		if !filepath.IsLocal(result.Media[i].File) {
			return outcome{}, failure{message: "The download failed.", permanent: true}
		}
		target, name = filepath.Join(work, result.Media[i].File), result.Media[i].Name
	}
	if info, err := os.Lstat(target); err != nil || !info.Mode().IsRegular() {
		return outcome{}, failure{message: "The download failed."}
	}
	file, err := media.Prepare(ctx, target, name, key)
	if err != nil {
		return outcome{}, err
	}
	if file.Type != "video" {
		return outcome{}, failure{message: "The download was not a video.", permanent: true}
	}
	return outcome{state: store.Done}, m.keep(j, file)
}

func (m *Manager) runTags(ctx context.Context, it *store.Item) (outcome, error) {
	it, err := m.Store.Update(it.User, it.ID, func(it *store.Item) error {
		it.SetRuleTags(tags.Rules(it))
		return nil
	})
	if err != nil {
		return outcome{}, err
	}
	settings, err := m.Accounts.Settings()
	if err != nil {
		return outcome{}, err
	}
	out := outcome{state: store.Done}
	// what is private is not sent to the AI service
	if settings.Tagger.Provider == "off" || m.Store.IsHidden(it.User, it.State.Private, it.Tags) || (it.Title == "" && it.Text == "" && len(it.Media) == 0) {
		return out, nil
	}
	existing, err := m.Store.Tags(it.User, store.NotHidden)
	if err != nil {
		return outcome{}, err
	}
	in := tags.Input{Title: it.Title, Text: it.Text}
	for _, tag := range existing {
		if !slices.Contains(it.State.RuleTags, tag.Name) {
			in.Existing = append(in.Existing, tag.Name)
		}
	}
	for _, kept := range it.Media {
		if kept.Thumb {
			in.Image, err = os.ReadFile(store.ThumbPath(it, kept.ID))
			if err != nil {
				return outcome{}, err
			}
			break
		}
	}
	suggested, err := tags.Suggest(ctx, settings.Tagger, in)
	if err != nil {
		log.Println("tagger:", err)
		return outcome{}, failure{message: "The AI service did not give any tags."}
	}
	_, err = m.Store.Update(it.User, it.ID, func(it *store.Item) error {
		it.AddTags(suggested)
		return nil
	})
	return out, err
}
