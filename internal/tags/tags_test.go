package tags

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"keepit/internal/accounts"
)

func TestBothServices(t *testing.T) {
	var path, key, body string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		path, key, body = r.URL.Path, r.Header.Get("X-Goog-Api-Key")+r.Header.Get("Authorization"), string(data)
		answer := "```json\n[\"Home Lab\", \"docker\", \"docker\", \"a\", \"b\", \"c\", \"d\"]\n```"
		if strings.Contains(path, "generateContent") {
			json.NewEncoder(w).Encode(map[string]any{"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{map[string]any{"text": answer}}}}}})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": answer}}}})
	}))
	defer server.Close()
	in := Input{Title: "My server", Text: "containers", Image: []byte{1, 2}, Existing: []string{"homelab", "food"}}
	for provider, want := range map[string][2]string{"gemini": {"/v1beta/models/m:generateContent", "test-key"}, "openai": {"/chat/completions", "Bearer test-key"}} {
		got, err := Suggest(context.Background(), accounts.Tagger{Provider: provider, BaseURL: server.URL, Model: "m", Key: "test-key"}, in)
		if err != nil || !slices.Equal(got, []string{"homelab", "docker", "a", "b", "c"}) {
			t.Error(provider, got, err)
		}
		if path != want[0] || key != want[1] || !strings.Contains(body, "My server") || !strings.Contains(body, "homelab, food") || !strings.Contains(body, "AQI=") {
			t.Error(provider, path, key, body)
		}
	}
}

func TestBadAnswer(t *testing.T) {
	if _, err := pick("I cannot help with that", nil); err == nil {
		t.Error("accepted")
	}
}
