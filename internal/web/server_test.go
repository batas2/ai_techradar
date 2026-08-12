package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/bfrackowiak/techradar/internal/radar"
)

const validRadar = `{"title":"t","edition":1,"quadrants":["A","B"],"rings":["R","S"],
                     "blips":[{"name":"n","ring":"R","quadrant":"A"}]}`

const brokenRadar = `{"title":"t","edition":1,"quadrants":["A","B"],"rings":["R","S"],
                      "blips":[{"name":"n","ring":"NOPE","quadrant":"A"}]}`

func siteFS(radarJSON string) fstest.MapFS {
	return fstest.MapFS{
		viewerPath: {Data: []byte(`<!doctype html><html><body><svg></svg></body></html>`)},
		DataPath:   {Data: []byte(radarJSON)},
	}
}

func serve(t *testing.T, src fstest.MapFS) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(Handler(src))
	t.Cleanup(srv.Close)
	return srv
}

func get(t *testing.T, url string) (*http.Response, string) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res, string(body)
}

func TestViewerIsServedAtRoot(t *testing.T) {
	srv := serve(t, siteFS(validRadar))

	for _, path := range []string{"/", "/index.html"} {
		res, body := get(t, srv.URL+path)
		if res.StatusCode != http.StatusOK {
			t.Errorf("GET %s: status %d", path, res.StatusCode)
		}
		if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Errorf("GET %s: content-type %q", path, ct)
		}
		if !strings.Contains(body, "<svg") {
			t.Errorf("GET %s does not look like the viewer: %s", path, body)
		}
	}
}

// The radar is edited while the server runs. A cached response means the
// author reloads and sees stale data, which is the one failure this package
// must never have.
func TestEverythingIsServedNoStore(t *testing.T) {
	srv := serve(t, siteFS(validRadar))

	for _, path := range []string{"/", "/" + DataPath} {
		res, _ := get(t, srv.URL+path)
		if cc := res.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
			t.Errorf("GET %s: cache-control %q, want no-store", path, cc)
		}
	}
}

func TestDataIsServedAndParses(t *testing.T) {
	srv := serve(t, siteFS(validRadar))

	res, body := get(t, srv.URL+"/"+DataPath)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status %d", res.StatusCode)
	}
	if _, err := radar.Parse(strings.NewReader(body)); err != nil {
		t.Errorf("served radar does not parse: %v", err)
	}
}

func TestMissingFileIs404(t *testing.T) {
	srv := serve(t, siteFS(validRadar))

	if res, _ := get(t, srv.URL+"/data/nope.json"); res.StatusCode != http.StatusNotFound {
		t.Errorf("status %d, want 404", res.StatusCode)
	}
}

func TestHealthz(t *testing.T) {
	t.Run("healthy", func(t *testing.T) {
		srv := serve(t, siteFS(validRadar))
		res, body := get(t, srv.URL+"/healthz")
		if res.StatusCode != http.StatusOK || !strings.HasPrefix(body, "ok:") {
			t.Errorf("status %d, body %q", res.StatusCode, body)
		}
	})

	t.Run("names the offending value", func(t *testing.T) {
		srv := serve(t, siteFS(brokenRadar))
		res, body := get(t, srv.URL+"/healthz")
		if res.StatusCode != http.StatusInternalServerError {
			t.Errorf("status %d, want 500", res.StatusCode)
		}
		if !strings.Contains(body, "NOPE") {
			t.Errorf("healthz should name the bad value, got %q", body)
		}
	})

	t.Run("reports unparseable data", func(t *testing.T) {
		src := siteFS(validRadar)
		src[DataPath] = &fstest.MapFile{Data: []byte(`{not json`)}
		srv := serve(t, src)

		res, body := get(t, srv.URL+"/healthz")
		if res.StatusCode != http.StatusInternalServerError || !strings.Contains(body, "does not parse") {
			t.Errorf("status %d, body %q", res.StatusCode, body)
		}
	})
}

func TestSourcePrefersDiskOverEmbedded(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "web", "index.html"), []byte("on disk"), 0o644); err != nil {
		t.Fatal(err)
	}

	src, origin, err := Source(dir, siteFS(validRadar))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(origin, dir) {
		t.Errorf("origin %q should name the directory", origin)
	}

	f, err := src.Open(viewerPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if b, _ := io.ReadAll(f); string(b) != "on disk" {
		t.Errorf("expected the on-disk copy, got %q", b)
	}
}

// Running from a directory with no viewer must still work: that is what makes
// a downloaded release self-contained.
func TestSourceFallsBackToTheFallback(t *testing.T) {
	t.Chdir(t.TempDir())

	_, origin, err := Source(".", siteFS(validRadar))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(origin, "built-in") {
		t.Errorf("origin %q should say it fell back", origin)
	}
}

// An explicit -dir that is wrong is an error, not a silent fallback to files
// the author is not editing.
func TestSourceRejectsAnExplicitDirectoryWithoutAViewer(t *testing.T) {
	if _, _, err := Source(t.TempDir(), siteFS(validRadar)); err == nil {
		t.Error("expected an error for an explicit directory with no viewer")
	}
}

func TestLoadReportsAMissingRadar(t *testing.T) {
	if _, err := Load(fstest.MapFS{}); err == nil {
		t.Error("expected an error when the data file is absent")
	}
}
