// Package sim streams this Mac's iOS Simulator to a page pocketd serves. serve-sim (Expo, Apache-2.0) runs a helper
// per simulator that captures its screen and takes input; the page reaches the helper through this handler, so a
// viewer needs only pocketd's port.
package sim

import (
	"cmp"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

//go:embed page.html
var page []byte

const Prefix = "/sim/"

var udidPattern = regexp.MustCompile(`^[0-9A-Fa-f-]{36}$`)

type Service struct {
	// Env is the login shell's environment, read on each call so a tool installed since is found.
	Env func() []string
	Dir string

	token string
	// install keeps two first opens from running npm at once.
	install sync.Mutex
	mu      sync.Mutex
	helpers map[string]int
}

func New(env func() []string, dir string) *Service {
	b := make([]byte, 16)
	rand.Read(b)
	return &Service{Env: env, Dir: dir, token: hex.EncodeToString(b), helpers: map[string]int{}}
}

// Path is the page's path on pocketd's listener. The token in it is what lets a request through, since a WebView
// can't send hello.
func (s *Service) Path() string { return Prefix + s.token + "/" }

func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rest, ok := strings.CutPrefix(r.URL.Path, s.Path())
	if !ok {
		http.NotFound(w, r)
		return
	}
	if helper, ok := strings.CutPrefix(rest, "helper/"); ok {
		s.proxy(w, r, strings.SplitN(helper, "/", 2)[0])
		return
	}
	if rest == "appstate" {
		s.proxy(w, r, r.URL.Query().Get("device"))
		return
	}
	if rest == "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(page)
		return
	}
	s.api(w, r, rest)
}

func (s *Service) api(w http.ResponseWriter, r *http.Request, route string) {
	q := r.URL.Query()
	var body struct{ UDID, Option, Value string }
	if r.Method == http.MethodPost {
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body)
	}
	udid := cmp.Or(body.UDID, q.Get("udid"))
	if udid != "" && !udidPattern.MatchString(udid) {
		reply(w, http.StatusBadRequest, errors.New("Not a simulator"))
		return
	}
	var out any
	var err error
	switch r.Method + " " + route {
	case "GET api/setup":
		out = s.setup(r.Context())
	case "GET api/devices":
		out, err = s.devices(r.Context())
	case "POST api/start":
		var port int
		if port, err = s.start(r.Context(), udid); err == nil {
			out = map[string]int{"port": port}
		}
	case "GET api/app":
		out, err = s.app(r.Context(), udid, q.Get("bundle"))
	case "GET api/activity":
		pid, _ := strconv.Atoi(q.Get("pid"))
		out = activity(r.Context(), pid)
	case "POST api/screenshot":
		out, err = s.screenshot(r.Context(), udid)
	case "GET api/ui":
		out, err = s.ui(r.Context(), udid, "", "")
	case "POST api/ui":
		if !option.MatchString(body.Option) || !option.MatchString(body.Value) {
			reply(w, http.StatusBadRequest, errors.New("Not a setting"))
			return
		}
		out, err = s.ui(r.Context(), udid, body.Option, body.Value)
	case "GET api/file":
		s.file(w, r, q.Get("path"))
		return
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		reply(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, out)
}

// A word, never a flag: it goes on serve-sim's command line.
var option = regexp.MustCompile(`^[a-z][a-z-]{0,39}$`)

func reply(w http.ResponseWriter, code int, v any) {
	if err, ok := v.(error); ok {
		v = map[string]string{"error": err.Error()}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

// proxy hands a stream, the input socket or the app feed to udid's helper. The helper refuses a socket whose Origin
// isn't its own host, so the request goes as if made to it directly.
func (s *Service) proxy(w http.ResponseWriter, r *http.Request, udid string) {
	s.mu.Lock()
	port, ok := s.helpers[udid]
	s.mu.Unlock()
	if !ok {
		reply(w, http.StatusNotFound, errors.New("This simulator isn't started"))
		return
	}
	to := &url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", port)}
	p := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(to)
			pr.Out.URL.Path = strings.TrimPrefix(r.URL.Path, strings.TrimSuffix(s.Path(), "/"))
			pr.Out.URL.RawPath = ""
			pr.Out.Header.Del("Origin")
		},
		// A stream is written as frames come; buffering would hold them.
		FlushInterval: -1,
	}
	p.ServeHTTP(w, r)
}

// file serves the PNGs the page shows: an app's icon in a simulator, or a screenshot.
func (s *Service) file(w http.ResponseWriter, r *http.Request, path string) {
	path = filepath.Clean(path)
	home, _ := os.UserHomeDir()
	within := func(dir string) bool { return strings.HasPrefix(path, dir+string(filepath.Separator)) }
	if filepath.Ext(path) != ".png" || !within(s.shots()) && !within(filepath.Join(home, "Library/Developer/CoreSimulator/Devices")) && !within("/Library/Developer/CoreSimulator/Volumes") {
		reply(w, http.StatusForbidden, errors.New("Not a simulator image"))
		return
	}
	w.Header().Set("Content-Type", "image/png")
	http.ServeFile(w, r, path)
}

func (s *Service) shots() string { return filepath.Join(s.Dir, "shots") }
