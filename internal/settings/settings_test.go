package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadMissingGivesDefaults(t *testing.T) {
	s, err := Load(filepath.Join(t.TempDir(), "nope", "config.json"))
	if err != nil || s.Theme != "" {
		t.Fatalf("Load = %+v, %v", s, err)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.json")
	if err := Save(path, Settings{Theme: "ocean"}); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil || s.Theme != "ocean" {
		t.Fatalf("Load = %+v, %v", s, err)
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Fatalf("leftover temporary files: %v", entries)
	}
}

// Keys a newer version wrote survive this version saving.
func TestUnknownKeysAreKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	os.WriteFile(path, []byte(`{"theme": "forest", "future_option": {"x": 1}}`), 0o600)

	s, err := Load(path)
	if err != nil || s.Theme != "forest" {
		t.Fatalf("Load = %+v, %v", s, err)
	}
	s.Theme = "mono"
	if err := Save(path, s); err != nil {
		t.Fatal(err)
	}
	var all map[string]any
	data, _ := os.ReadFile(path)
	json.Unmarshal(data, &all)
	if all["theme"] != "mono" || all["future_option"] == nil {
		t.Fatalf("saved %s", data)
	}
}

func TestBadFileIsAnError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	os.WriteFile(path, []byte(`{not json`), 0o600)
	if _, err := Load(path); err == nil {
		t.Fatal("expected an error for a broken file")
	}
}

// The palette is stored as individual, named colours that can be edited.
func TestPaletteIsStoredAsIndividualColours(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := Save(path, Settings{Theme: "ocean", Colors: &Palette{Accent: "39", Self: "#00ffcc", Authors: []string{"117", "81"}}}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	var raw struct {
		Theme  string         `json:"theme"`
		Colors map[string]any `json:"colors"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if raw.Theme != "ocean" || raw.Colors["accent"] != "39" || raw.Colors["self"] != "#00ffcc" || len(raw.Colors["authors"].([]any)) != 2 {
		t.Fatalf("file:\n%s", data)
	}
	s, _ := Load(path)
	if s.Colors == nil || s.Colors.Self != "#00ffcc" {
		t.Fatalf("loaded %+v", s.Colors)
	}
}

func TestModulesRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := Save(path, Settings{Modules: map[string]bool{"chatlog": true}}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	var raw map[string]any
	json.Unmarshal(data, &raw)
	if m, _ := raw["modules"].(map[string]any); m["chatlog"] != true {
		t.Fatalf("file:\n%s", data)
	}
	s, err := Load(path)
	if err != nil || !s.Modules["chatlog"] || s.Modules["other"] {
		t.Fatalf("Load = %+v, %v", s, err)
	}
}
