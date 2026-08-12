// Package web serves the viewer and the radar data over HTTP.
//
// Everything is served with no-store: the radar is edited while the server
// runs, and an author who reloads and sees yesterday's data stops trusting the
// page. That is the one failure this package must never have.
package web

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"

	"github.com/bfrackowiak/techradar/internal/mcp"
	"github.com/bfrackowiak/techradar/internal/radar"
)

// DataPath is where the viewer expects its data, relative to the page. The
// same relative path works under this server and on a static host with no
// build step, which is why it is a constant rather than a setting.
const DataPath = "data/radar.json"

const viewerPath = "web/index.html"

// AgentInfo tells the viewer how to connect an agent to this radar. It is
// published only by a running server: on a static host there is no process to
// connect to, the endpoint 404s, and the viewer hides the panel.
type AgentInfo struct {
	Command string        `json:"command"`
	Args    []string      `json:"args"`
	Tools   []mcp.ToolDoc `json:"tools"`
}

// Handler routes the viewer, the data, a health check and the agent panel.
func Handler(src fs.FS, agent *AgentInfo) http.Handler {
	files := http.FileServer(http.FS(src))
	mux := http.NewServeMux()

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			serveFile(w, r, src, viewerPath, "text/html; charset=utf-8")
			return
		}
		noStore(w)
		files.ServeHTTP(w, r)
	})

	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		rad, err := loadFrom(src)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if probs := rad.Validate(false); len(probs) > 0 {
			w.WriteHeader(http.StatusInternalServerError)
			for _, p := range probs {
				fmt.Fprintln(w, p)
			}
			return
		}
		fmt.Fprintf(w, "ok: %d blips, edition %d\n", len(rad.Blips), rad.Edition)
	})

	mux.HandleFunc("/agent-info.json", func(w http.ResponseWriter, r *http.Request) {
		if agent == nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		noStore(w)
		_ = json.NewEncoder(w).Encode(agent)
	})

	return mux
}

// Load reads the radar out of a served source.
func Load(src fs.FS) (*radar.Radar, error) { return loadFrom(src) }

func loadFrom(src fs.FS) (*radar.Radar, error) {
	f, err := src.Open(DataPath)
	if err != nil {
		return nil, fmt.Errorf("%s not found", DataPath)
	}
	defer f.Close()

	rad, err := radar.Parse(f)
	if err != nil {
		return nil, fmt.Errorf("%s does not parse: %w", DataPath, err)
	}
	return rad, nil
}

// Source resolves what to serve. Files on disk win so the edit-reload loop
// works; the embedded fallback is what makes a downloaded binary useful on its
// own. An explicit directory that lacks a viewer is an error rather than a
// silent fallback, because the author would be editing files nobody serves.
func Source(dir string, fallback fs.FS) (src fs.FS, origin string, err error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, "", err
	}

	onDisk := os.DirFS(abs)
	if _, err := fs.Stat(onDisk, viewerPath); err == nil {
		return onDisk, abs, nil
	}
	if dir != "." {
		return nil, "", fmt.Errorf("no %s under %s", viewerPath, abs)
	}
	return fallback, "built-in copy (no " + viewerPath + " in the current directory)", nil
}

func serveFile(w http.ResponseWriter, r *http.Request, src fs.FS, name, contentType string) {
	f, err := src.Open(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()

	w.Header().Set("Content-Type", contentType)
	noStore(w)
	_, _ = io.Copy(w, f)
}

func noStore(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store, must-revalidate")
}
