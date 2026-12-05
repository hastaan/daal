package main

import (
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"daal/bundle-go/bundle"
	"daal/publisher/deploy/freshness/backends/gittag/gittagtest"
)

// `wb fakegithub` is GitHub, and the other public readers of a GitHub
// repository, for the update ladder (specs/update-ladder-v2.md §4,
// docs/update-ladder-v2.md §4.1 to §4.4). One TLS listener on every
// address of GitHubNet answers for every name below and routes by the
// Host header:
//
//	api.github.com               the REST API the publisher's note-gittag
//	                             verb writes through. Every call is passed
//	                             to the publisher side's own fake
//	                             (publisher/deploy/freshness/backends/
//	                             gittag/gittagtest), imported, not copied:
//	                             the rig does not keep a second idea of
//	                             what GitHub's API answers.
//	github.com                   /<o>/<r>/tags.atom: the tag feed (the
//	                             newest 10 tags, as GitHub serves it).
//	raw.githubusercontent.com    /<o>/<r>/<tag>/<file>: a file at a tag.
//	data.jsdelivr.com            /v1/packages/gh/<o>/<r>: the version list.
//	cdn. fastly. gcore.jsdelivr.net   /gh/<o>/<r>@<tag>/<file>.
//	proxy.golang.org goproxy.cn goproxy.io
//	                             /github.com/<o>/<r>/@v/list and
//	                             /@v/<tag>.mod: the Go module proxies.
//
// The readers answer from github-state.json, which this process writes
// after every call that changes the API fake: what the publisher wrote
// is what every reader serves, with no delay (real mirrors lag; that is
// not modelled). proxy.golang.org reached through Google's front is
// answered by `wb fakegoogle` from the same file (fakegfe.go).
//
// github-plant.json (read on every request) adds tags the rig wrote
// itself: a note the real writer cannot make, because it always seals
// the right name (the ladder's "wrong name" refusal, ops_ladder.go).
//
// Every request is a line in github-requests.jsonl: which address it
// reached, from where (address and port: one TCP connection is one
// from), the SNI, the host, the method, which reader answered it and
// the status. The path is not logged: it names the repository and the
// tag, and a tag carries a sealed note. The token is never logged.
const (
	githubReqFile   = "github-requests.jsonl"
	githubStateFile = "github-state.json"
	githubPlantFile = "github-plant.json"
	githubTokenFile = "github-token"
	// GitHubLogin is the account the lab's token belongs to. The
	// repository is created under it.
	GitHubLogin = "wb-family"
)

// GitHubRequest is one line of github-requests.jsonl.
type GitHubRequest struct {
	TS     string `json:"ts"`
	Addr   string `json:"addr"`
	From   string `json:"from"`
	SNI    string `json:"sni"`
	Host   string `json:"host"`
	Method string `json:"method"`
	Part   string `json:"part"` // api | feed | raw | versions | file | list | mod | other
	Status int    `json:"status"`
}

// GitHubRequests reads the request log of a run.
func GitHubRequests(run string) []GitHubRequest {
	body, _ := os.ReadFile(filepath.Join(run, githubReqFile))
	var out []GitHubRequest
	for _, l := range strings.Split(string(body), "\n") {
		var q GitHubRequest
		if json.Unmarshal([]byte(l), &q) == nil && q.TS != "" {
			out = append(out, q)
		}
	}
	return out
}

// gitTagFiles is one tag of a repository as the readers serve it.
type gitTagFiles struct {
	Name  string `json:"name"`
	N     string `json:"n"`
	GoMod string `json:"go_mod"`
}

// gitRepoState is one repository as the readers serve it.
type gitRepoState struct {
	Owner string        `json:"owner"`
	Name  string        `json:"name"`
	Tags  []gitTagFiles `json:"tags"`
}

// gitPlant is one tag the rig wrote itself (github-plant.json).
type gitPlant struct {
	Owner string `json:"owner"`
	Repo  string `json:"repo"`
	Tag   string `json:"tag"`
	N     string `json:"n"`
}

// gitHubNames are the names this fake answers for.
var gitHubNames = []string{"api.github.com", "github.com", "raw.githubusercontent.com", "data.jsdelivr.com",
	"cdn.jsdelivr.net", "fastly.jsdelivr.net", "gcore.jsdelivr.net", "proxy.golang.org", "goproxy.cn", "goproxy.io"}

type githubFake struct {
	run   string
	api   *gittagtest.Fake
	proxy *httputil.ReverseProxy
	// apiMu serialises the API calls and the state dump after each, so
	// the dump never reads the fake while another call changes it.
	apiMu sync.Mutex
	logMu sync.Mutex
	logf  *os.File
}

func cmdFakeGitHub(args []string) int {
	fs := flag.NewFlagSet("fakegithub", flag.ExitOnError)
	run := fs.String("run-dir", "", "")
	_ = fs.Parse(args)
	g := &githubFake{run: *run, api: gittagtest.New()}
	var err error
	if g.logf, err = os.OpenFile(filepath.Join(*run, githubReqFile), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err != nil {
		log.Fatalf("fakegithub: %v", err)
	}
	// The lab's one token: a classic token that may create public
	// repositories. Written 0600 for the driver, which hands it to the
	// verb in a creds file and never prints it.
	tok := make([]byte, 20)
	_, _ = rand.Read(tok)
	token := "ghp_" + hex.EncodeToString(tok)
	g.api.AddToken(token, &gittagtest.Account{Login: GitHubLogin, Scopes: []string{"public_repo"}})
	if err := os.WriteFile(filepath.Join(*run, githubTokenFile), []byte(token), 0o600); err != nil {
		log.Fatalf("fakegithub: %v", err)
	}
	target, _ := url.Parse(g.api.URL())
	g.proxy = httputil.NewSingleHostReverseProxy(target)
	g.dumpState()

	labCA, labKey, err := loadCA(*run)
	if err != nil {
		log.Fatalf("fakegithub: %v", err)
	}
	var cmu sync.Mutex
	cache := map[string]*tls.Certificate{}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"},
		GetCertificate: func(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
			name := strings.ToLower(h.ServerName)
			if !contains(gitHubNames, name) {
				name = "github.com"
			}
			cmu.Lock()
			defer cmu.Unlock()
			if c, ok := cache[name]; ok {
				return c, nil
			}
			c, err := mintLeaf(labCA, labKey, name)
			if err == nil {
				cache[name] = c
			}
			return c, err
		}}
	ln, err := net.Listen("tcp4", ":443")
	if err != nil {
		log.Fatalf("fakegithub: %v", err)
	}
	fmt.Println("fakegithub: listening")
	srv := &http.Server{Handler: g, TLSConfig: cfg, ReadHeaderTimeout: 20 * time.Second}
	log.Fatal(srv.ServeTLS(ln, "", ""))
	return 1
}

func (g *githubFake) ServeHTTP(w0 http.ResponseWriter, r *http.Request) {
	w := &statusRecorder{ResponseWriter: w0, status: 200}
	q := GitHubRequest{From: r.RemoteAddr, Host: strings.ToLower(strings.Split(r.Host, ":")[0]), Method: r.Method}
	if la, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok {
		q.Addr, _, _ = net.SplitHostPort(la.String())
	}
	if r.TLS != nil {
		q.SNI = strings.ToLower(r.TLS.ServerName)
	}
	defer func() {
		q.TS, q.Status = time.Now().UTC().Format(time.RFC3339Nano), w.status
		line, _ := json.Marshal(q)
		g.logMu.Lock()
		g.logf.Write(append(line, '\n'))
		g.logMu.Unlock()
	}()
	if q.Host == "api.github.com" {
		q.Part = "api"
		g.apiMu.Lock()
		defer g.apiMu.Unlock()
		g.proxy.ServeHTTP(w, r)
		if r.Method != "GET" {
			g.dumpState()
		}
		return
	}
	q.Part = serveGitReaders(g.run, q.Host, w, r)
}

// dumpState writes what the API fake holds as the readers serve it.
// Called with apiMu held.
func (g *githubFake) dumpState() {
	var repos []gitRepoState
	for _, r := range g.api.Repos {
		st := gitRepoState{Owner: r.Owner, Name: r.Name}
		for _, t := range g.api.TagNames(r.Owner, r.Name) {
			files := g.api.Files(r.Owner, r.Name, t)
			st.Tags = append(st.Tags, gitTagFiles{Name: t, N: string(files["n"]), GoMod: string(files["go.mod"])})
		}
		repos = append(repos, st)
	}
	body, _ := json.Marshal(repos)
	tmp := filepath.Join(g.run, githubStateFile+".tmp")
	if os.WriteFile(tmp, body, 0o644) == nil {
		_ = os.Rename(tmp, filepath.Join(g.run, githubStateFile))
	}
}

// gitRepos is what the readers serve now: the API fake's state and the
// rig's planted tags.
func gitRepos(run string) map[string]*gitRepoState {
	out := map[string]*gitRepoState{}
	var repos []gitRepoState
	_ = loadJSON(filepath.Join(run, githubStateFile), &repos)
	for i := range repos {
		r := repos[i]
		out[strings.ToLower(r.Owner+"/"+r.Name)] = &r
	}
	var plants []gitPlant
	_ = loadJSON(filepath.Join(run, githubPlantFile), &plants)
	for _, p := range plants {
		k := strings.ToLower(p.Owner + "/" + p.Repo)
		r := out[k]
		if r == nil {
			r = &gitRepoState{Owner: p.Owner, Name: p.Repo}
			out[k] = r
		}
		r.Tags = append(r.Tags, gitTagFiles{Name: p.Tag, N: p.N, GoMod: plantGoMod(p.Owner, p.Repo, p.N)})
	}
	return out
}

// plantGoMod is a go.mod carrying text in comment lines, the shape the
// writer uses (gittag.GoModCommentWidth): the Go proxies serve it.
func plantGoMod(owner, repo, text string) string {
	var b strings.Builder
	b.WriteString("module github.com/" + owner + "/" + repo + "\n\n")
	for len(text) > 0 {
		n := 64
		if n > len(text) {
			n = len(text)
		}
		b.WriteString("// " + text[:n] + "\n")
		text = text[n:]
	}
	b.WriteString("\ngo 1.21\n")
	return b.String()
}

// tagSeq orders tags newest first: note tags by their sequence, any
// other tag after them.
func tagSeq(name string) uint64 {
	if !strings.HasPrefix(name, "v") {
		name = "v" + name
	}
	seq, _, ok := bundle.ParseGitNoteTag(name)
	if !ok {
		return 0
	}
	return seq
}

func (r *gitRepoState) newestFirst() []gitTagFiles {
	out := append([]gitTagFiles(nil), r.Tags...)
	sort.SliceStable(out, func(a, b int) bool { return tagSeq(out[a].Name) > tagSeq(out[b].Name) })
	return out
}

// tag finds a tag by name. exact is how GitHub's raw files and the Go
// proxies answer: the tag's own name or 404. Only jsDelivr is lenient
// (its version list drops the leading v, and its files take either
// form), so a reader that asked GitHub or a Go proxy for "0.1.0-…" finds
// nothing here, as it would there.
func (r *gitRepoState) tag(name string, exact bool) (gitTagFiles, bool) {
	for _, t := range r.Tags {
		if t.Name == name || (!exact && (t.Name == "v"+name || "v"+t.Name == name)) {
			return t, true
		}
	}
	return gitTagFiles{}, false
}

// goModuleUnescape undoes the Go proxy protocol's case encoding.
func goModuleUnescape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '!' && i+1 < len(s) {
			i++
			b.WriteString(strings.ToUpper(string(s[i])))
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// serveGitReaders answers one reader request for host and says which
// reader it was ("other" for none). Shared with `wb fakegoogle`, which
// answers proxy.golang.org behind Google's front.
func serveGitReaders(run, host string, w http.ResponseWriter, r *http.Request) string {
	if r.Method != "GET" {
		http.Error(w, "Method Not Allowed", 405)
		return "other"
	}
	repos := gitRepos(run)
	path := r.URL.Path
	notFound := func(part string) string {
		http.Error(w, "Not Found", 404)
		return part
	}
	switch host {
	case "github.com":
		p := strings.Split(strings.Trim(path, "/"), "/")
		if len(p) != 3 || p[2] != "tags.atom" {
			return notFound("other")
		}
		repo := repos[strings.ToLower(p[0]+"/"+p[1])]
		if repo == nil {
			return notFound("feed")
		}
		w.Header().Set("Content-Type", "application/atom+xml; charset=utf-8")
		_, _ = io.WriteString(w, atomFeed(repo))
		return "feed"
	case "raw.githubusercontent.com":
		p := strings.SplitN(strings.Trim(path, "/"), "/", 4)
		if len(p) != 4 {
			return notFound("raw")
		}
		repo := repos[strings.ToLower(p[0]+"/"+p[1])]
		if repo == nil {
			return notFound("raw")
		}
		t, ok := repo.tag(p[2], true)
		if !ok {
			return notFound("raw")
		}
		body, ok := tagFile(t, p[3])
		if !ok {
			return notFound("raw")
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, body)
		return "raw"
	case "data.jsdelivr.com":
		rest, ok := strings.CutPrefix(path, "/v1/packages/gh/")
		if !ok {
			return notFound("other")
		}
		repo := repos[strings.ToLower(strings.Trim(rest, "/"))]
		if repo == nil {
			return notFound("versions")
		}
		var vs []map[string]string
		for _, t := range repo.newestFirst() {
			vs = append(vs, map[string]string{"version": strings.TrimPrefix(t.Name, "v")})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"type": "gh", "name": repo.Owner + "/" + repo.Name, "versions": vs})
		return "versions"
	case "cdn.jsdelivr.net", "fastly.jsdelivr.net", "gcore.jsdelivr.net":
		rest, ok := strings.CutPrefix(path, "/gh/")
		if !ok {
			return notFound("other")
		}
		p := strings.SplitN(rest, "/", 3)
		if len(p) != 3 {
			return notFound("file")
		}
		name, ref, ok := strings.Cut(p[1], "@")
		if !ok {
			return notFound("file")
		}
		repo := repos[strings.ToLower(p[0]+"/"+name)]
		if repo == nil {
			return notFound("file")
		}
		t, ok := repo.tag(ref, false)
		if !ok {
			return notFound("file")
		}
		body, ok := tagFile(t, p[2])
		if !ok {
			return notFound("file")
		}
		_, _ = io.WriteString(w, body)
		return "file"
	case "proxy.golang.org", "goproxy.cn", "goproxy.io":
		mod, at, ok := strings.Cut(strings.TrimPrefix(path, "/"), "/@v/")
		if !ok {
			return notFound("other")
		}
		mod = goModuleUnescape(mod)
		rp, ok := strings.CutPrefix(mod, "github.com/")
		if !ok {
			return notFound("list")
		}
		repo := repos[strings.ToLower(rp)]
		if repo == nil {
			http.Error(w, "not found: module "+mod+": no matching versions", 404)
			return "list"
		}
		if at == "list" {
			var names []string
			for _, t := range repo.Tags {
				names = append(names, t.Name)
			}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = io.WriteString(w, strings.Join(names, "\n")+"\n")
			return "list"
		}
		ver, ok := strings.CutSuffix(at, ".mod")
		if !ok {
			return notFound("mod")
		}
		t, ok := repo.tag(goModuleUnescape(ver), true)
		if !ok || t.GoMod == "" {
			return notFound("mod")
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, t.GoMod)
		return "mod"
	}
	return notFound("other")
}

func tagFile(t gitTagFiles, name string) (string, bool) {
	switch name {
	case "n":
		return t.N, t.N != ""
	case "go.mod":
		return t.GoMod, t.GoMod != ""
	}
	return "", false
}

// atomFeed is GitHub's tags.atom for a repository: the newest 10 tags.
func atomFeed(r *gitRepoState) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<feed xmlns="http://www.w3.org/2005/Atom" xmlns:media="http://search.yahoo.com/mrss/" xml:lang="en-US">` + "\n")
	b.WriteString("  <id>tag:github.com,2008:https://github.com/" + r.Owner + "/" + r.Name + "/releases</id>\n")
	b.WriteString("  <title>Tags from " + r.Name + "</title>\n")
	b.WriteString("  <updated>" + time.Now().UTC().Format(time.RFC3339) + "</updated>\n")
	tags := r.newestFirst()
	if len(tags) > 10 {
		tags = tags[:10]
	}
	for _, t := range tags {
		b.WriteString("  <entry>\n")
		b.WriteString("    <id>tag:github.com,2008:Repository/1/" + t.Name + "</id>\n")
		b.WriteString("    <updated>" + time.Now().UTC().Format(time.RFC3339) + "</updated>\n")
		b.WriteString(`    <link rel="alternate" type="text/html" href="https://github.com/` + r.Owner + "/" + r.Name + "/releases/tag/" + t.Name + `"/>` + "\n")
		b.WriteString("    <title>" + t.Name + "</title>\n")
		b.WriteString("    <author><name>" + r.Owner + "</name></author>\n")
		b.WriteString("  </entry>\n")
	}
	b.WriteString("</feed>\n")
	return b.String()
}

// ---- the world's side ---------------------------------------------------

// The GitHub namespace: two-sided like Google's (addons_net.go). The
// phone reaches it through the censor; the publisher abroad through the
// lab's internet. One address per name, so the censor's view and the
// request log both say which reader a connection was for.
const (
	NSGitHub           = "github"
	GitHubNet          = "198.19.12.0/24"
	GitHubLinkCensor   = "198.19.10.13"
	GitHubLinkHere     = "198.19.10.14"
	GitHubLinkInet     = "198.18.12.1"
	GitHubLinkInetHere = "198.18.12.2"
	CensorDevGitHub    = "to-github"
	GitHubAPIIP        = "198.19.12.12"
)

// gitHubAddr is each name's address in GitHubNet.
var gitHubAddr = map[string]string{
	"github.com":                "198.19.12.10",
	"raw.githubusercontent.com": "198.19.12.11",
	"api.github.com":            GitHubAPIIP,
	"data.jsdelivr.com":         "198.19.12.20",
	"cdn.jsdelivr.net":          "198.19.12.21",
	"fastly.jsdelivr.net":       "198.19.12.22",
	"gcore.jsdelivr.net":        "198.19.12.23",
	"proxy.golang.org":          "198.19.12.30",
	"goproxy.cn":                "198.19.12.31",
	"goproxy.io":                "198.19.12.32",
}

// githubPhoneHosts are the hosts lines a phone needs: every reader. Not
// api.github.com: a phone never writes.
func githubPhoneHosts() []string {
	var out []string
	for _, n := range gitHubNames {
		if n != "api.github.com" {
			out = append(out, gitHubAddr[n]+" "+n)
		}
	}
	return out
}

// BringUpGitHub starts the GitHub stand-in. The publisher's /etc/hosts
// gains api.github.com only: github.com stays the release mirror the
// box downloads from (world.go). Once per world.
func (rc *RunCtx) BringUpGitHub() error {
	if nsExists(NSGitHub) {
		return nil
	}
	if err := rc.twoSidedNS(NSGitHub, CensorDevGitHub, GitHubLinkCensor, GitHubLinkHere, "github", GitHubLinkInet, GitHubLinkInetHere, GitHubNet); err != nil {
		return err
	}
	if _, err := Spawn(rc.P, "fakegithub", nil, inNS(NSGitHub, filepath.Join(rc.P.Bin, "wb"), "fakegithub", "--run-dir", rc.P.Run)...); err != nil {
		return err
	}
	if err := appendHosts(rc.P.Hosts(), []string{GitHubAPIIP + " api.github.com"}); err != nil {
		return err
	}
	if !waitFor(rc.Ctx, 10*time.Second, func() bool {
		_, err := os.Stat(filepath.Join(rc.P.Run, githubTokenFile))
		return err == nil && rc.tcpFrom(NSPublisher, GitHubAPIIP, 443) && rc.tcpFrom(NSCensor, gitHubAddr["github.com"], 443)
	}) {
		return fmt.Errorf("the GitHub stand-in did not come up; see logs/fakegithub.log")
	}
	return nil
}

// phoneHostsWithGitHub is a phone's /etc/hosts that finds every reader
// of the git-tag write (and Google's names, for the front door).
func (rc *RunCtx) phoneHostsWithGitHub() (string, error) {
	out := filepath.Join(rc.P.Run, "hosts-phone-github")
	base, _ := os.ReadFile("/etc/hosts")
	if err := os.WriteFile(out, base, 0o644); err != nil {
		return "", err
	}
	lines := githubPhoneHosts()
	if nsExists(NSGoogle) {
		lines = append(lines, googleHosts()...)
	}
	return out, appendHosts(out, lines)
}

// githubToken is the lab's token (never printed).
func (rc *RunCtx) githubToken() string {
	b, _ := os.ReadFile(filepath.Join(rc.P.Run, githubTokenFile))
	return strings.TrimSpace(string(b))
}

// requestsFrom keeps the requests from one address made at or after t.
func requestsFrom(qs []GitHubRequest, addr string, t time.Time) []GitHubRequest {
	var out []GitHubRequest
	for _, q := range qs {
		ts, _ := time.Parse(time.RFC3339Nano, q.TS)
		if ts.Before(t) {
			continue
		}
		if h, _, _ := net.SplitHostPort(q.From); addr != "" && h != addr {
			continue
		}
		out = append(out, q)
	}
	return out
}

// conns counts the distinct TCP connections behind a list of requests.
func conns(froms []string) int {
	seen := map[string]bool{}
	for _, f := range froms {
		seen[f] = true
	}
	return len(seen)
}
