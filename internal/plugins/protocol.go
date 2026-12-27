// Package plugins runs the programs that read pages and download media. A
// plugin gets a Request as JSON on standard input, writes files into OutDir and
// prints a Result as JSON. See docs/server-notes.md.
package plugins

// Request is what a plugin is asked to do.
type Request struct {
	URL      string `json:"url"`
	Want     string `json:"want"` // "text" or "video"
	HTMLFile string `json:"htmlFile,omitempty"`
	OutDir   string `json:"outDir"`
	// FromBrowser is set when the HTML was sent by the "Save to KeepIt" button.
	FromBrowser bool `json:"fromBrowser,omitempty"`
	// Proxy must be used for every request the plugin makes.
	Proxy     string            `json:"proxy"`
	MaxHeight int               `json:"maxHeight"`
	MaxMB     int               `json:"maxMB"`
	Tools     map[string]string `json:"tools"`
}

// Media is one file the plugin found: an address for the server to fetch, or a
// file the plugin wrote into OutDir.
type Media struct {
	Type string `json:"type"` // image, video or file
	URL  string `json:"url,omitempty"`
	File string `json:"file,omitempty"`
	Name string `json:"name,omitempty"`
	Key  string `json:"key,omitempty"`
}

type Result struct {
	Title    string  `json:"title,omitempty"`
	Text     string  `json:"text,omitempty"`
	Media    []Media `json:"media,omitempty"`
	HasVideo bool    `json:"hasVideo,omitempty"`
	// NeedsBrowser: the site does not give this page to servers.
	NeedsBrowser bool `json:"needsBrowser,omitempty"`
	// Error is a reason in plain English; Permanent means trying again is useless.
	Error     string `json:"error,omitempty"`
	Permanent bool   `json:"permanent,omitempty"`
}
