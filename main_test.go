package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestEmbeddedAssetsArePresent(t *testing.T) {
	// A binary that embeds neither the viewer nor a sample radar is useless on
	// its own, which is the whole point of shipping one file.
	for _, name := range []string{"web/index.html", "data/radar.json"} {
		b, err := embedded.ReadFile(name)
		if err != nil {
			t.Fatalf("embedded %s: %v", name, err)
		}
		if len(b) == 0 {
			t.Fatalf("embedded %s is empty", name)
		}
	}
}

// The viewer must fetch "data/radar.json" relative to the page. That exact
// path is what makes the same file work under `techradar serve` and on a
// static host with no build step, so it is worth pinning down.
func TestViewerFetchesTheRelativeDataPath(t *testing.T) {
	b, err := embedded.ReadFile("web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	html := string(b)
	if !strings.Contains(html, `fetch("data/radar.json`) {
		t.Error(`viewer should fetch "data/radar.json" relative to the page`)
	}
	if strings.Contains(html, `"../data/radar.json`) {
		t.Error("viewer must not reach above the page directory for its data")
	}
}

func TestHandlerServesViewerAtRoot(t *testing.T) {
	srv := httptest.NewServer(handler(embedded))
	defer srv.Close()

	for _, path := range []string{"/", "/index.html"} {
		res, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()

		if res.StatusCode != http.StatusOK {
			t.Errorf("GET %s: status %d", path, res.StatusCode)
		}
		if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Errorf("GET %s: content-type %q", path, ct)
		}
		if !strings.Contains(string(body), "<svg") {
			t.Errorf("GET %s: does not look like the viewer", path)
		}
		if cc := res.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
			t.Errorf("GET %s: cache-control %q, want no-store", path, cc)
		}
	}
}

func TestHandlerServesDataWithoutCaching(t *testing.T) {
	// The radar is edited while the server runs; a cached response means the
	// author reloads and sees stale data, which is the one thing that must
	// never happen in the edit loop.
	srv := httptest.NewServer(handler(embedded))
	defer srv.Close()

	res, err := http.Get(srv.URL + "/data/radar.json")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		t.Fatalf("status %d", res.StatusCode)
	}
	if cc := res.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Errorf("cache-control %q, want no-store", cc)
	}

	rad, err := Parse(res.Body)
	if err != nil {
		t.Fatalf("served radar does not parse: %v", err)
	}
	if len(rad.Blips) == 0 {
		t.Error("served radar has no blips")
	}
}

func TestHandlerMissingFileIs404(t *testing.T) {
	srv := httptest.NewServer(handler(embedded))
	defer srv.Close()

	res, err := http.Get(srv.URL + "/data/nope.json")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("status %d, want 404", res.StatusCode)
	}
}

func TestHealthzReportsValidationProblems(t *testing.T) {
	good := httptest.NewServer(handler(embedded))
	defer good.Close()

	res, err := http.Get(good.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Errorf("healthz on the sample: status %d, body %s", res.StatusCode, body)
	}
	if !strings.HasPrefix(string(body), "ok:") {
		t.Errorf("healthz body %q", body)
	}

	broken := fstest.MapFS{
		"web/index.html": {Data: []byte("<html></html>")},
		"data/radar.json": {Data: []byte(`{"title":"t","edition":1,"quadrants":["A","B"],
		                                   "rings":["R","S"],"blips":[{"name":"n","ring":"NOPE","quadrant":"A"}]}`)},
	}
	bad := httptest.NewServer(handler(broken))
	defer bad.Close()

	res, err = http.Get(bad.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusInternalServerError {
		t.Errorf("healthz on a broken radar: status %d, want 500", res.StatusCode)
	}
	if !strings.Contains(string(body), "NOPE") {
		t.Errorf("healthz should name the offending value, got %q", body)
	}
}

func TestResolveSourcePrefersDiskOverEmbedded(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "web", "index.html"), []byte("on disk"), 0o644); err != nil {
		t.Fatal(err)
	}

	src, origin, err := resolveSource(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(origin, dir) {
		t.Errorf("origin %q should name the directory", origin)
	}
	f, err := src.Open("web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b, _ := io.ReadAll(f)
	if string(b) != "on disk" {
		t.Errorf("expected the on-disk copy, got %q", b)
	}
}

func TestResolveSourceFallsBackToEmbedded(t *testing.T) {
	// Running the binary from a directory with no web/ must still work: that is
	// what makes a downloaded release self-contained.
	t.Chdir(t.TempDir())

	_, origin, err := resolveSource(".")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(origin, "built-in") {
		t.Errorf("origin %q should say it fell back to the built-in copy", origin)
	}
}

func TestResolveSourceRejectsAnExplicitDirectoryWithoutViewer(t *testing.T) {
	// An explicit -dir that is wrong should be an error, not a silent fallback
	// to embedded assets the author is not editing.
	if _, _, err := resolveSource(t.TempDir()); err == nil {
		t.Error("expected an error for an explicit directory with no web/index.html")
	}
}

func TestInitWritesAndRefusesToClobber(t *testing.T) {
	dir := t.TempDir()

	if err := cmdInit([]string{dir}); err != nil {
		t.Fatalf("init: %v", err)
	}
	for _, name := range []string{"web/index.html", "data/radar.json"} {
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
	f, err := os.Open(filepath.Join(dir, "data", "radar.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rad, err := Parse(f)
	if err != nil {
		t.Fatalf("scaffolded radar does not parse: %v", err)
	}
	if probs := rad.Validate(true); len(probs) > 0 {
		t.Errorf("scaffolded radar fails strict validation: %v", probs)
	}
}

func TestValidateCommandExitsNonZeroOnProblems(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "radar.json")
	if err := os.WriteFile(path, []byte(`{"title":"t","edition":1,"quadrants":["A","B"],
	    "rings":["R","S"],"blips":[{"name":"n","ring":"NOPE","quadrant":"A"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := cmdValidate([]string{"-quiet", path}); err == nil {
		t.Error("expected validate to report an error for an unknown ring")
	}
	if err := cmdValidate([]string{"-quiet", "data/radar.json"}); err != nil {
		t.Errorf("expected the sample radar to validate, got %v", err)
	}
	if err := cmdValidate([]string{"-quiet", "-strict", "data/radar.json"}); err != nil {
		t.Errorf("expected the sample radar to pass strict validation, got %v", err)
	}
	if err := cmdValidate([]string{"-quiet", filepath.Join(dir, "absent.json")}); err == nil {
		t.Error("expected an error for a missing file")
	}
}
