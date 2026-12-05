package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The readers' fake answers a tag the way the real service does: GitHub's
// raw files and the Go proxies want the tag's own name, only jsDelivr
// takes it without the leading v (its version list drops it). A reader
// that asked GitHub for "0.1.0-…" would find nothing there, so it must
// find nothing here either (FINDINGS review R-RIG-11).
func TestGitReadersTagNameExactness(t *testing.T) {
	run := t.TempDir()
	const tag = "v0.1.0-abcdefghijklmnopqrstuvwxyz"
	repos := []gitRepoState{{Owner: "wb-family", Name: "family-notes",
		Tags: []gitTagFiles{{Name: tag, N: "note-body", GoMod: "module x\n"}}}}
	b, _ := json.Marshal(repos)
	if err := os.WriteFile(filepath.Join(run, githubStateFile), b, 0o644); err != nil {
		t.Fatal(err)
	}
	bare := strings.TrimPrefix(tag, "v")
	cases := []struct {
		host, path string
		want       int
	}{
		{"raw.githubusercontent.com", "/wb-family/family-notes/" + tag + "/n", 200},
		{"raw.githubusercontent.com", "/wb-family/family-notes/" + bare + "/n", 404},
		{"proxy.golang.org", "/github.com/wb-family/family-notes/@v/" + tag + ".mod", 200},
		{"proxy.golang.org", "/github.com/wb-family/family-notes/@v/" + bare + ".mod", 404},
		{"goproxy.cn", "/github.com/wb-family/family-notes/@v/" + bare + ".mod", 404},
		{"cdn.jsdelivr.net", "/gh/wb-family/family-notes@" + tag + "/n", 200},
		{"cdn.jsdelivr.net", "/gh/wb-family/family-notes@" + bare + "/n", 200},
	}
	for _, c := range cases {
		w := httptest.NewRecorder()
		serveGitReaders(run, c.host, w, httptest.NewRequest("GET", "https://"+c.host+c.path, nil))
		if w.Code != c.want {
			t.Errorf("%s%s: status %d, want %d", c.host, c.path, w.Code, c.want)
		}
	}
}

// The Google fake must not log the path of a Go proxy request: it names
// the repository and the note's tag, and the evidence directory is
// shared. The GitHub fake logs no path for the same requests (R-RIG-8).
func TestGoogleFakeLogsNoGoProxyPath(t *testing.T) {
	run := t.TempDir()
	logf, err := os.Create(filepath.Join(run, "google-requests.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer logf.Close()
	g := &googleFake{run: run, logf: logf}
	r := httptest.NewRequest("GET", "https://proxy.golang.org/github.com/wb-family/family-notes/@v/list", nil)
	g.ServeHTTP(httptest.NewRecorder(), r)
	body, _ := os.ReadFile(logf.Name())
	if !strings.Contains(string(body), `"goproxy-`) {
		t.Fatalf("no goproxy line logged: %s", body)
	}
	if strings.Contains(string(body), "family-notes") || strings.Contains(string(body), "@v") {
		t.Errorf("the log names the repository or a version: %s", body)
	}
}
