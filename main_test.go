package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bfrackowiak/techradar/internal/radar"
	"github.com/bfrackowiak/techradar/internal/web"
)

func TestEmbeddedAssetsArePresent(t *testing.T) {
	// A binary embedding neither the viewer nor a sample is useless on its
	// own, which is the whole point of shipping one file.
	for _, name := range []string{"web/index.html", web.DataPath} {
		b, err := embedded.ReadFile(name)
		if err != nil {
			t.Fatalf("embedded %s: %v", name, err)
		}
		if len(b) == 0 {
			t.Fatalf("embedded %s is empty", name)
		}
	}
}

// The viewer must fetch its data at the path relative to the page. That exact
// string is what makes one file work under `techradar serve` and on a static
// host with no build step, so it is worth pinning down.
func TestViewerFetchesTheRelativeDataPath(t *testing.T) {
	b, err := embedded.ReadFile("web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	html := string(b)

	if !strings.Contains(html, `fetch("`+web.DataPath) {
		t.Errorf("viewer should fetch %q relative to the page", web.DataPath)
	}
	if strings.Contains(html, `"../`+web.DataPath) {
		t.Error("viewer must not reach above the page directory for its data")
	}
}

func TestInitWritesAndRefusesToClobber(t *testing.T) {
	dir := t.TempDir()

	if err := cmdInit([]string{dir}); err != nil {
		t.Fatalf("init: %v", err)
	}
	for _, name := range []string{"web/index.html", web.DataPath} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(name))); err != nil {
			t.Errorf("init did not write %s: %v", name, err)
		}
	}

	if err := cmdInit([]string{dir}); err == nil {
		t.Error("init over existing files should fail without -force")
	}
	if err := cmdInit([]string{"-force", dir}); err != nil {
		t.Errorf("init -force: %v", err)
	}

	// What init writes must itself be a valid radar.
	rad, err := radar.Load(filepath.Join(dir, filepath.FromSlash(web.DataPath)))
	if err != nil {
		t.Fatalf("scaffolded radar: %v", err)
	}
	if probs := rad.Validate(true); len(probs) > 0 {
		t.Errorf("scaffolded radar fails strict validation: %v", probs)
	}
}

func TestValidateCommand(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "radar.json")
	if err := os.WriteFile(bad, []byte(`{"title":"t","edition":1,"quadrants":["A","B"],
	    "rings":["R","S"],"blips":[{"name":"n","ring":"NOPE","quadrant":"A"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name    string
		args    []string
		wantErr bool
	}{
		{"reports an unknown ring", []string{"-quiet", bad}, true},
		{"accepts the sample", []string{"-quiet", web.DataPath}, false},
		{"accepts the sample under strict", []string{"-quiet", "-strict", web.DataPath}, false},
		{"reports a missing file", []string{"-quiet", filepath.Join(dir, "absent.json")}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := cmdValidate(tc.args)
			if tc.wantErr != (err != nil) {
				t.Errorf("cmdValidate(%v) error = %v, wantErr %v", tc.args, err, tc.wantErr)
			}
		})
	}
}

func TestDefaultPath(t *testing.T) {
	if got := defaultPath(""); got != web.DataPath {
		t.Errorf("defaultPath(\"\") = %q, want %q", got, web.DataPath)
	}
	if got := defaultPath("other.json"); got != "other.json" {
		t.Errorf("defaultPath should pass an explicit path through, got %q", got)
	}
}
