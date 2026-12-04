package ghapp

import (
	"context"
	"crypto/rsa"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"pocketd/internal/atomicfile"
)

var remote = regexp.MustCompile(`(?i)^(?:(?:https?|ssh|git)://)?(?:[^@/]+@)?github\.com(?::\d+)?[:/]([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+?)(?:\.git)?/?$`)

// Repo is "owner/name", lowercased as GitHub reads it, of a github.com remote URL in any spelling git
// takes: https, ssh with or without a port, scp-like, or the bare host. An ssh host alias of the user's
// (git@github-work:o/r.git) is not one: only ~/.ssh/config knows it is GitHub, so a Bot there gets no
// credentials rather than the user's.
func Repo(url string) (string, bool) {
	m := remote.FindStringSubmatch(strings.TrimSpace(url))
	if m == nil {
		return "", false
	}
	return strings.ToLower(m[1] + "/" + m[2]), true
}

// Service hands Bot sessions the App's identity on GitHub, when the client set one up and installed it on the
// session's repository. Each installation gets a gh config folder, whose hosts.yml Refresh keeps current, and
// a folder of its own for the Bot's git, ssh and shell config.
type Service struct {
	// Dir holds one gh config folder per installation.
	Dir string
	// Helper is git's credential helper: pocketd's git-credential.
	Helper string
	// AppID is the App the client set up; "" is none.
	AppID   func() string
	LoadKey func() (*rsa.PrivateKey, error)
	// Remote is the URL of cwd's origin.
	Remote func(cwd string) (string, error)
	API    string
	HTTP   *http.Client
	Now    func() time.Time

	mu      sync.Mutex
	client  *Client
	written map[int64]string
}

// current is the client of the App set up now; nil for none. Another App starts from nothing.
func (s *Service) current() *Client {
	id := s.AppID()
	s.mu.Lock()
	defer s.mu.Unlock()
	if id == "" {
		s.client, s.written = nil, nil
		return nil
	}
	if s.client == nil || s.client.AppID != id {
		s.client = &Client{API: s.API, AppID: id, Key: s.LoadKey, HTTP: s.HTTP, Now: s.Now}
		s.written = map[int64]string{}
	}
	return s.client
}

// Env is how a Bot of role in cwd acts on GitHub: as the App when the client set one up and installed it on
// cwd's repository, else with no GitHub credentials at all. Every failure ends there, and says why for the
// Bot's PM to tell the client, because a Bot that acted as the user could merge its own work.
func (s *Service) Env(ctx context.Context, cwd, role string) Env {
	c := s.current()
	if c == nil {
		return s.noCreds(role, "no GitHub App is set up for the bots")
	}
	url, err := s.Remote(cwd)
	if err != nil {
		return s.noCreds(role, "pocketd couldn't read this folder's origin: "+err.Error())
	}
	repo, ok := Repo(url)
	if !ok {
		return s.noCreds(role, "this folder's origin ("+url+") isn't a github.com URL pocketd can read")
	}
	inst, err := c.Installation(ctx, repo)
	if err != nil {
		if errors.Is(err, ErrNotInstalled) {
			return s.noCreds(role, "the bots' GitHub App isn't installed on "+repo)
		}
		log.Printf("bots: GitHub App for %s: %v", repo, err)
		return s.noCreds(role, "GitHub didn't say whether the bots' App is installed on "+repo+": "+err.Error())
	}
	dir, bot, err := s.write(ctx, c, inst)
	if err != nil {
		log.Printf("bots: GitHub App for %s: %v", repo, err)
		return s.noCreds(role, "pocketd couldn't get the bots' GitHub App token for "+repo+": "+err.Error())
	}
	own := filepath.Join(s.Dir, "app-"+strconv.FormatInt(inst, 10))
	env := AppEnv(own, s.Helper, dir, bot)
	// The deny script stands in for ssh and for git's password prompt, and it runs when the credential
	// helper gave git nothing. It must not blame ssh for that, so it says neither how nor why: the
	// helper's own stderr carries the reason, and pocketd.log keeps it.
	s.writeOwn(own, env, "the bot has no GitHub credentials for this repository; see pocketd.log")
	return env
}

// noCreds is a Bot of role with no GitHub credentials, isolated from the user's git, gh and shell config all
// the same, so nothing of the user's can sign a push in for it.
func (s *Service) noCreds(role, why string) Env {
	if s.Dir == "" {
		return NoCreds(role, why)
	}
	own := filepath.Join(s.Dir, "no-github")
	env := noCredsEnv(own, filepath.Join(own, "gh"), role, why)
	if err := os.MkdirAll(filepath.Join(own, "gh"), 0o700); err != nil {
		log.Printf("bots: %v", err)
	}
	s.writeOwn(own, env, why)
	return env
}

// writeOwn puts the Bot's own config folder in place, and logs one it could not write: the Bot then has less
// than this env promises, never the user's own credentials.
func (s *Service) writeOwn(dir string, env Env, why string) {
	if err := writeIdentity(dir, env, why); err != nil {
		log.Printf("bots: %v", err)
	}
}

// Token is a token for repo ("owner/name") that git's credential helper hands git.
func (s *Service) Token(ctx context.Context, repo string) (string, error) {
	c := s.current()
	if c == nil {
		return "", errors.New("no GitHub App is set up for bots")
	}
	inst, err := c.Installation(ctx, repo)
	if err != nil {
		return "", err
	}
	t, err := c.Token(ctx, inst)
	return t.Value, err
}

// write puts installation's current token in its gh config folder's hosts.yml, when it isn't there
// already, and returns the folder and the App's bot user.
func (s *Service) write(ctx context.Context, c *Client, inst int64) (string, Bot, error) {
	t, err := c.Token(ctx, inst)
	if err != nil {
		return "", Bot{}, err
	}
	bot, err := c.Bot(ctx)
	if err != nil {
		return "", Bot{}, err
	}
	dir := filepath.Join(s.Dir, strconv.FormatInt(inst, 10))
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client != c {
		return "", Bot{}, errors.New("the GitHub App changed")
	}
	if s.written[inst] == t.Value {
		return dir, bot, nil
	}
	if err := WriteConfig(dir, t.Value, bot.Login()); err != nil {
		return "", Bot{}, err
	}
	s.written[inst] = t.Value
	return dir, bot, nil
}

// Refresh rewrites each gh config folder whose token is due for replacing.
func (s *Service) Refresh(ctx context.Context) {
	c := s.current()
	if c == nil {
		return
	}
	for _, inst := range s.installations() {
		if _, _, err := s.write(ctx, c, inst); err != nil {
			log.Printf("bots: GitHub App installation %d: %v", inst, err)
		}
	}
}

// installations are the installations a gh config folder was handed out for, read off Dir rather than
// memory: a pocketd that replaced another one inherits its Bot terminals, whose gh keeps reading the
// hosts.yml the old pocketd wrote, and GitHub stops taking that token within the hour.
func (s *Service) installations() []int64 {
	seen := map[int64]bool{}
	s.mu.Lock()
	for inst := range s.written {
		seen[inst] = true
	}
	s.mu.Unlock()
	entries, err := os.ReadDir(s.Dir)
	if err != nil && !os.IsNotExist(err) {
		log.Printf("bots: %v", err)
	}
	for _, e := range entries {
		if inst, err := strconv.ParseInt(e.Name(), 10, 64); err == nil && e.IsDir() {
			seen[inst] = true
		}
	}
	insts := make([]int64, 0, len(seen))
	for inst := range seen {
		insts = append(insts, inst)
	}
	slices.Sort(insts)
	return insts
}

// Run calls Refresh every minute while running says a Bot session runs, until ctx ends. A token is replaced
// refreshBefore its expiry, so gh never reads one with less than four minutes left.
func (s *Service) Run(ctx context.Context, running func() bool) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if running() {
				s.Refresh(ctx)
			}
		}
	}
}

// WriteConfig makes dir a gh config folder signed in to github.com as user with token, in the layout gh
// has read since 2.40 so it migrates nothing, readable only by the user.
func WriteConfig(dir, token, user string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := atomicfile.Write(filepath.Join(dir, "config.yml"), []byte("version: \"1\"\ngit_protocol: https\n"), 0o600); err != nil {
		return err
	}
	hosts := "github.com:\n" +
		"    users:\n" +
		"        " + yamlString(user) + ":\n" +
		"            oauth_token: " + yamlString(token) + "\n" +
		"    git_protocol: https\n" +
		"    oauth_token: " + yamlString(token) + "\n" +
		"    user: " + yamlString(user) + "\n"
	return atomicfile.Write(filepath.Join(dir, "hosts.yml"), []byte(hosts), 0o600)
}

// yamlString quotes s for YAML: a bot login holds brackets.
func yamlString(s string) string { return strconv.Quote(s) }
