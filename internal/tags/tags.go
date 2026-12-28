// Package tags chooses automatic tags: always the type and the site, and with a
// configured AI service a few topics as well.
package tags

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"keepit/internal/accounts"
	"keepit/internal/store"
)

// Rules are the tags that need no AI.
func Rules(it *store.Item) []string {
	return []string{it.Kind(), it.Site}
}

const (
	maxTags = 5
	maxText = 6000
)

// Input is what the AI service gets to see of one item.
type Input struct {
	Title    string
	Text     string
	Image    []byte // a small JPEG, or nil
	Existing []string
}

var endpoints = map[string]struct{ base, model string }{
	"gemini": {"https://generativelanguage.googleapis.com", "gemini-flash-lite-latest"},
	"openai": {"https://api.openai.com/v1", "gpt-5-mini"},
}

func prompt(in Input) string {
	text := []rune(in.Text)
	existing := in.Existing[:min(len(in.Existing), 200)]
	return "Choose tags for a saved item. Answer with a JSON array of at most 5 short lower-case tags and nothing else. " +
		"Use the existing tags whenever one fits and make a new one only if none does. Do not use the content type or the site name as a tag.\n" +
		"Existing tags: " + strings.Join(existing, ", ") + "\n" +
		"Title: " + in.Title + "\n" +
		"Text:\n" + string(text[:min(len(text), maxText)])
}

// request builds the call for Gemini or for an OpenAI-compatible service.
func request(ctx context.Context, t accounts.Tagger, in Input) (*http.Request, error) {
	defaults, known := endpoints[t.Provider]
	if !known {
		return nil, errors.New("unknown tagger provider")
	}
	base, model := strings.TrimRight(t.BaseURL, "/"), t.Model
	if base == "" {
		base = defaults.base
	}
	if model == "" {
		model = defaults.model
	}
	image := base64.StdEncoding.EncodeToString(in.Image)
	var url string
	var body any
	header := http.Header{"Content-Type": {"application/json"}}
	if t.Provider == "gemini" {
		parts := []any{map[string]any{"text": prompt(in)}}
		if len(in.Image) > 0 {
			parts = append(parts, map[string]any{"inline_data": map[string]any{"mime_type": "image/jpeg", "data": image}})
		}
		url = base + "/v1beta/models/" + model + ":generateContent"
		body = map[string]any{"contents": []any{map[string]any{"parts": parts}}}
		header.Set("X-Goog-Api-Key", t.Key)
	} else {
		var content any = prompt(in)
		if len(in.Image) > 0 {
			content = []any{map[string]any{"type": "text", "text": prompt(in)},
				map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/jpeg;base64," + image}}}
		}
		url = base + "/chat/completions"
		body = map[string]any{"model": model, "messages": []any{map[string]any{"role": "user", "content": content}}}
		if t.Key != "" {
			header.Set("Authorization", "Bearer "+t.Key)
		}
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(encoded))
	if err != nil {
		return nil, err
	}
	r.Header = header
	return r, nil
}

type answer struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

// Suggest asks the service. The address is set by the administrator and may be
// on the home network, so it does not go through the download proxy.
func Suggest(ctx context.Context, t accounts.Tagger, in Input) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	r, err := request(ctx, t, in)
	if err != nil {
		return nil, err
	}
	response, err := http.DefaultClient.Do(r)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the AI service answered %d: %.200s", response.StatusCode, body)
	}
	var a answer
	if err := json.Unmarshal(body, &a); err != nil {
		return nil, err
	}
	var text string
	if len(a.Candidates) > 0 {
		for _, p := range a.Candidates[0].Content.Parts {
			text += p.Text
		}
	} else if len(a.Choices) > 0 {
		text = a.Choices[0].Message.Content
	}
	return pick(text, in.Existing)
}

// plain ignores the differences between "Home Lab", "home-lab" and "homelab".
func plain(tag string) string {
	return strings.NewReplacer("-", "", "_", "", " ", "").Replace(store.NormalTag(tag))
}

// pick reads the array out of the answer and prefers the user's own spelling.
func pick(text string, existing []string) ([]string, error) {
	start, end := strings.Index(text, "["), strings.LastIndex(text, "]")
	var suggested []string
	if start < 0 || end < start || json.Unmarshal([]byte(text[start:end+1]), &suggested) != nil {
		return nil, errors.New("the AI service did not answer with a list of tags")
	}
	known := map[string]string{}
	for _, tag := range existing {
		known[plain(tag)] = tag
	}
	var out []string
	for _, tag := range suggested {
		if own := known[plain(tag)]; own != "" {
			tag = own
		} else {
			tag = store.NormalTag(tag)
		}
		if tag != "" && !slices.Contains(out, tag) && len(out) < maxTags {
			out = append(out, tag)
		}
	}
	return out, nil
}
