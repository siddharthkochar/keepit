package store

import "time"

// View is an item as the API shows it (docs/api.md).
type View struct {
	ID           string      `json:"id"`
	Version      int         `json:"version"`
	Kind         string      `json:"kind"`
	URL          string      `json:"url"`
	Site         string      `json:"site"`
	Title        string      `json:"title"`
	Text         string      `json:"text"`
	Tags         []string    `json:"tags"`
	Created      time.Time   `json:"created"`
	Updated      time.Time   `json:"updated"`
	TrashedAt    *time.Time  `json:"trashedAt"`
	Complete     bool        `json:"complete"`
	Media        []MediaView `json:"media"`
	Jobs         []JobView   `json:"jobs"`
	NeedsBrowser bool        `json:"needsBrowser"`
	// Private is the item's own mark; Hidden is also true because of a private tag.
	Private bool `json:"private,omitempty"`
	Hidden  bool `json:"hidden,omitempty"`
	// SharedWith and Ask are worked out when the owner reads; they are not stored.
	SharedWith []string `json:"sharedWith,omitempty"`
	Ask        []Ask    `json:"ask,omitempty"`
	Existing   bool     `json:"existing,omitempty"`
	Match      *Match   `json:"match,omitempty"`
}

type MediaView struct {
	ID       string  `json:"id"`
	Type     string  `json:"type"`
	Name     string  `json:"name"`
	Mime     string  `json:"mime"`
	Size     int64   `json:"size"`
	Width    int     `json:"width"`
	Height   int     `json:"height"`
	Duration float64 `json:"duration"`
	URL      string  `json:"url"`
	Thumb    string  `json:"thumb"`
}

type JobView struct {
	Part     string  `json:"part"`
	State    string  `json:"state"`
	Message  string  `json:"message"`
	Progress float64 `json:"progress"`
}

// Ask is a shared tag that waits for the owner's Yes or No on this item.
type Ask struct {
	Tag    string   `json:"tag"`
	People []string `json:"people"`
}

type Match struct {
	Field string `json:"field"`
	Line  string `json:"line"`
}

const listTextLength = 300

func (it *Item) View() View {
	v := View{ID: it.ID, Version: it.State.Version, Kind: it.Kind(), URL: it.URL, Site: it.Site, Title: it.Title, Text: it.Text,
		Tags: it.Tags, Created: it.Created, Updated: it.Updated, TrashedAt: it.State.TrashedAt, Complete: it.Complete(),
		Media: []MediaView{}, Jobs: []JobView{}, NeedsBrowser: it.State.NeedsBrowser, Private: it.State.Private}
	if v.Tags == nil {
		v.Tags = []string{}
	}
	for _, m := range it.Media {
		mv := MediaView{ID: m.ID, Type: m.Type, Name: m.Name, Mime: m.Mime, Size: m.Size, Width: m.Width, Height: m.Height,
			Duration: m.Duration, URL: "/media/" + it.ID + "/" + m.ID}
		if m.Thumb {
			mv.Thumb = "/thumb/" + it.ID + "/" + m.ID
		}
		v.Media = append(v.Media, mv)
	}
	for _, name := range PartNames {
		if p, ok := it.State.Parts[name]; ok {
			progress := 0.0
			if p.State == Done {
				progress = 1
			}
			v.Jobs = append(v.Jobs, JobView{Part: name, State: p.State, Message: p.Message, Progress: progress})
		}
	}
	return v
}

// Short is the view used in lists.
func (v View) Short() View {
	if runes := []rune(v.Text); len(runes) > listTextLength {
		v.Text = string(runes[:listTextLength])
	}
	return v
}
