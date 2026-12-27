package accounts

import (
	"database/sql"
	"encoding/json"
	"errors"
)

type Tagger struct {
	Provider string `json:"provider"` // off, gemini or openai
	BaseURL  string `json:"baseUrl"`
	Model    string `json:"model"`
	Key      string `json:"key,omitempty"`
	KeySet   bool   `json:"keySet"`
}

type Video struct {
	MaxHeight int `json:"maxHeight"`
	MaxMB     int `json:"maxMB"`
}

type Workers struct {
	Video int `json:"video"`
	Other int `json:"other"`
}

type Settings struct {
	Tagger    Tagger  `json:"tagger"`
	Video     Video   `json:"video"`
	Workers   Workers `json:"workers"`
	PublicURL string  `json:"publicUrl"`
}

func DefaultSettings() Settings {
	return Settings{Tagger: Tagger{Provider: "off"}, Video: Video{MaxHeight: 720, MaxMB: 500}, Workers: Workers{Video: 1, Other: 2}}
}

// Value reads one stored JSON value into out, which keeps its content if there is none.
func (a *Accounts) Value(key string, out any) error {
	var value string
	err := a.db.QueryRow("SELECT value FROM settings WHERE key = ?", key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(value), out)
}

func (a *Accounts) SetValue(key string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = a.db.Exec("INSERT OR REPLACE INTO settings VALUES(?,?)", key, string(data))
	return err
}

func (a *Accounts) Settings() (Settings, error) {
	s := DefaultSettings()
	err := a.Value("settings", &s)
	s.Tagger.KeySet = s.Tagger.Key != ""
	return s, err
}
