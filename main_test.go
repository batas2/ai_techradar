package main

import (
	"bytes"
	"encoding/json"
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

// The viewer's agent panel is driven by the endpoint the server publishes, and
// must degrade quietly where that endpoint does not exist.
func TestViewerConsumesTheAgentEndpoint(t *testing.T) {
	b, err := embedded.ReadFile("web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	html := string(b)

	if !strings.Contains(html, "agent-info.json") {
		t.Error("viewer should ask the server how to connect an agent")
	}
	if !strings.Contains(html, "agent-btn") {
		t.Error("viewer should carry the agent panel trigger")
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

// writeRadar puts a radar on disk and returns its path.
func writeRadar(t *testing.T, dir, name string, rad *radar.Radar) string {
	t.Helper()

	path := filepath.Join(dir, name)
	b, err := json.MarshalIndent(rad, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func twoEditions(t *testing.T) (dir, oldPath, newPath string) {
	t.Helper()
	dir = t.TempDir()

	base := func(edition int, ring, movement string) *radar.Radar {
		return &radar.Radar{
			Title: "T", Edition: edition, Date: "2026-01-01",
			Quadrants: []string{"A", "B"},
			Rings:     []string{"Adopt", "Trial", "Assess", "Hold"},
			Blips: []radar.Blip{{
				Name: "X", Ring: ring, Quadrant: "A", Movement: movement,
				EditionAdded: 1, EditionUpdated: edition,
			}},
		}
	}
	oldPath = writeRadar(t, dir, "old.json", base(1, "Trial", radar.MovementNoChange))
	// A ring move that the radar denies: the contradiction diff exists to find.
	newPath = writeRadar(t, dir, "new.json", base(2, "Adopt", radar.MovementNoChange))
	return dir, oldPath, newPath
}

func TestDiffCommandReportsAContradiction(t *testing.T) {
	_, oldPath, newPath := twoEditions(t)

	var out bytes.Buffer
	if err := cmdDiff([]string{oldPath, newPath}, &out); err != nil {
		t.Fatalf("cmdDiff: %v", err)
	}

	got := out.String()
	for _, want := range []string{"RING MOVES", "Trial -> Adopt", "PROBLEMS", "movement says NO CHANGE"} {
		if !strings.Contains(got, want) {
			t.Errorf("diff output is missing %q\n---\n%s", want, got)
		}
	}
}

// The CI use: a pull request whose movement field lies must fail the build.
func TestDiffFailOnProblems(t *testing.T) {
	_, oldPath, newPath := twoEditions(t)

	var out bytes.Buffer
	if err := cmdDiff([]string{oldPath, newPath}, &out); err != nil {
		t.Errorf("without -fail-on-problems the command should still succeed, got %v", err)
	}
	if err := cmdDiff([]string{"-fail-on-problems", oldPath, newPath}, &out); err == nil {
		t.Error("expected a non-zero exit when the radar contradicts itself")
	}
}

func TestDiffFormats(t *testing.T) {
	_, oldPath, newPath := twoEditions(t)

	for _, tc := range []struct{ format, want string }{
		{"text", "RING MOVES"},
		{"markdown", "## Ring moves"},
		{"html", "<!doctype html>"},
		{"json", `"kind": "ring-move"`},
	} {
		t.Run(tc.format, func(t *testing.T) {
			var out bytes.Buffer
			if err := cmdDiff([]string{"-format", tc.format, oldPath, newPath}, &out); err != nil {
				t.Fatalf("cmdDiff: %v", err)
			}
			if !strings.Contains(out.String(), tc.want) {
				t.Errorf("%s output is missing %q\n---\n%s", tc.format, tc.want, out.String())
			}
		})
	}

	t.Run("unknown format", func(t *testing.T) {
		var out bytes.Buffer
		if err := cmdDiff([]string{"-format", "pdf", oldPath, newPath}, &out); err == nil {
			t.Error("expected an error for an unsupported format")
		}
	})
}

func TestDiffWritesToAFile(t *testing.T) {
	dir, oldPath, newPath := twoEditions(t)
	out := filepath.Join(dir, "changelog.html")

	var stdout bytes.Buffer
	if err := cmdDiff([]string{"-format", "html", "-o", out, oldPath, newPath}, &stdout); err != nil {
		t.Fatalf("cmdDiff: %v", err)
	}
	if !strings.Contains(stdout.String(), "wrote "+out) {
		t.Errorf("expected the destination to be reported, got %q", stdout.String())
	}

	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("reading the written report: %v", err)
	}
	if !strings.Contains(string(b), "<!doctype html>") {
		t.Error("the written file should be the HTML report")
	}
}

func TestDiffArgumentErrors(t *testing.T) {
	_, oldPath, _ := twoEditions(t)

	cases := [][]string{
		{},                          // no files
		{oldPath},                   // only one file
		{oldPath, "does-not-exist"}, // unreadable second file
		{"does-not-exist", oldPath}, // unreadable first file
	}
	for _, args := range cases {
		var out bytes.Buffer
		if err := cmdDiff(args, &out); err == nil {
			t.Errorf("cmdDiff(%v) should have failed", args)
		}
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

func TestAgentInfoDescribesTheMCPCommand(t *testing.T) {
	info := agentInfo(".")
	if info == nil {
		t.Skip("the test binary's path is unresolvable on this platform")
	}
	if len(info.Args) < 2 || info.Args[0] != "mcp" {
		t.Errorf("agent info should invoke the mcp subcommand, got %v", info.Args)
	}
	if !filepath.IsAbs(info.Args[2]) {
		t.Errorf("the directory handed to an agent must be absolute, got %q", info.Args[2])
	}
	if len(info.Tools) == 0 {
		t.Error("agent info should advertise the available tools")
	}
}
