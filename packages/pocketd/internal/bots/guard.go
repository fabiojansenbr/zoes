package bots

import (
	"bytes"
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"pocketd/internal/gitcmd"
)

// The guard is a mistake-catcher, not the security boundary: it stops a Bot doing by habit what the Software
// house leaves to the client (merging, pushing to main, pushing a tag or cutting a release, deploying
// production) and the PM writing code. It reads a Bash command as the shell does, through `if`, loops, `$( )`,
// `bash -c`, `eval`, `xargs` and the usual wrappers, and denies a push or deploy whose target it can't tell. A
// Bot that means to get around it can, and the PM's writes through Bash (`cat >`, `sed -i`) are not read at
// all. The boundary is GitHub's: the ruleset on main and the production Environment's required reviewer, or,
// on a plan that has neither, the production workflow's client gate job (ADR 0009).

// Call is what a PreToolUse hook is told of a tool call, as far as the guard reads it.
type Call struct {
	Tool  string          `json:"tool_name"`
	Input json.RawMessage `json:"tool_input"`
	Cwd   string          `json:"cwd"`
	// Agent is the session's --agent, as software-house:pm, or a subagent's own type for the subagent's calls.
	Agent string `json:"agent_type"`
}

// Session is what the guard knows of the claude session a hook runs for.
type Session struct {
	// Teams holds every Team's folder.
	Teams string
	// Bot is who the session runs as, read from its claude's argv; nil for a session that is no Bot or can't be
	// read. A subagent's calls carry the subagent's agent_type, so this is how the guard knows they are the PM's.
	Bot *Bot
	Git Git
}

// Git answers what the guard asks git of a folder. Each answer is "" when git can't tell.
type Git struct {
	// Branch is the branch checked out in dir.
	Branch func(dir string) string
	// PushesTo is the remote branch a push naming no branch sends branch to, as push.default and the remote's
	// push refspecs make it.
	PushesTo func(dir, branch string) string
	// Tag tells whether name is a tag in dir. ok is false when git can't tell, and the guard then denies the
	// push rather than guess.
	Tag func(dir, name string) (tag, ok bool)
}

// LocalGit asks the git on this machine.
var LocalGit = Git{Branch: checkedOut, PushesTo: pushesTo, Tag: isTag}

func checkedOut(dir string) string {
	out, err := gitcmd.Command("-C", dir, "symbolic-ref", "--quiet", "--short", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func isTag(dir, name string) (tag, ok bool) {
	out, err := gitcmd.Command("-C", dir, "tag", "--list", "--", name).Output()
	if err != nil {
		return false, false
	}
	return strings.TrimSpace(string(out)) != "", true
}

func pushesTo(dir, branch string) string {
	out, err := gitcmd.Command("-C", dir, "rev-parse", "--symbolic-full-name", branch+"@{push}").Output()
	if err != nil {
		return ""
	}
	ref := strings.TrimSpace(string(out))
	remotes, _ := gitcmd.Command("-C", dir, "remote").Output()
	for _, r := range strings.Fields(string(remotes)) {
		if rest, ok := strings.CutPrefix(ref, "refs/remotes/"+r+"/"); ok {
			return rest
		}
	}
	return ""
}

// SessionBot is the Bot a claude started with argv runs as: the Software house agent it was given, in the Team
// whose folder it was given. nil for any other claude.
func SessionBot(argv []string) *Bot {
	var b *Bot
	team := ""
	for i := 1; i < len(argv) && argv[i] != "--"; i++ {
		flag, value, eq := strings.Cut(argv[i], "=")
		if flag != "--agent" && flag != "--add-dir" {
			continue
		}
		if !eq && i+1 < len(argv) {
			i++
			value = argv[i]
		}
		if role, ok := strings.CutPrefix(value, Plugin+":"); ok && flag == "--agent" {
			b = &Bot{Role: Role(role)}
		} else if id, ok := TeamIn(value); ok && flag == "--add-dir" {
			team = id
		}
	}
	if b != nil {
		b.Team = team
	}
	return b
}

const (
	denyMerge      = "Bots never merge a pull request: the client presses Merge on it themselves. Report that it is ready instead."
	denyMain       = "Bots never push to main or master: push a branch of your own and open a pull request."
	denyProduction = "Bots never deploy production: it deploys when the client merges to main."
	denyTag        = "Bots never push a tag or cut a release: a tag deploys production, so the client tags and releases themselves. Say which commit is ready instead."
	denyUnread     = "The guard could not read this command, so it can't tell that it doesn't merge, push to main, push a tag or deploy production: "
	unreadHint     = ". Write the branch, endpoint or workflow out plainly, with no variable or $( ) where they go."
)

func unread(why string) string { return denyUnread + why + unreadHint }

var writes = []string{"Edit", "Write", "MultiEdit", "NotebookEdit"}

// Guard is why c is denied, or "" to let it through.
func Guard(c Call, s Session) string {
	if slices.Contains(writes, c.Tool) {
		if roleOf(c.Agent) == PM || s.Bot != nil && s.Bot.Role == PM {
			return pmWrite(c, s)
		}
		return ""
	}
	if c.Tool != "Bash" {
		return ""
	}
	var in struct {
		Command string `json:"command"`
	}
	json.Unmarshal(c.Input, &in)
	g := &guard{git: s.Git, dir: c.Cwd, branches: map[string]word{}}
	return g.script(in.Command)
}

func roleOf(agent string) Role {
	return Role(strings.TrimPrefix(agent, Plugin+":"))
}

// pmWrite lets the PM, and any subagent of its session, write only inside its own team's folder, as the path
// lands once every link in it is followed.
func pmWrite(c Call, s Session) string {
	var in struct {
		File     string `json:"file_path"`
		Notebook string `json:"notebook_path"`
	}
	json.Unmarshal(c.Input, &in)
	path := cmp.Or(in.File, in.Notebook)
	if !filepath.IsAbs(path) {
		path = c.Cwd + string(filepath.Separator) + path
	}
	if s.Bot != nil && s.Bot.Team != "" {
		own, ok := resolve(TeamDir(s.Teams, s.Bot.Team))
		file, ok2 := resolve(path)
		if rel, err := filepath.Rel(own, file); ok && ok2 && err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return ""
		}
	}
	return "The PM never writes code: it writes only in its own team folder. Hire a Dev with delegate_task (bot \"dev\") to change " + path + "."
}

// resolve is path with every link in it followed, as a write would follow them. false when a part past the
// deepest folder that exists steps back with "..", which only the write itself would settle.
func resolve(path string) (string, bool) {
	var rest []string
	for p := path; ; {
		if real, err := filepath.EvalSymlinks(p); err == nil {
			if slices.Contains(rest, "..") {
				return "", false
			}
			slices.Reverse(rest)
			return filepath.Join(append([]string{real}, rest...)...), true
		}
		i := strings.LastIndexAny(p, `/`+string(filepath.Separator))
		if i < 0 {
			return "", false
		}
		parent := p[:i]
		if i == 0 {
			parent = p[:1]
		}
		if parent == p {
			return "", false
		}
		rest = append(rest, p[i+1:])
		p = parent
	}
}

// guard reads one Bash command. dir is the folder the next command runs in, unless lost: a cd it couldn't read.
type guard struct {
	git      Git
	dir      string
	lost     bool
	branches map[string]word // the branch a git switch or checkout earlier in the command left in a folder
	depth    int
}

// word is a shell word as it reaches the command, ok when no expansion the guard can't do is in it. raw is how
// it was written.
type word struct {
	s, raw string
	ok     bool
}

// risky is what an unreadable command must not mention.
var risky = regexp.MustCompile(`push|merge|workflow|api|dispatches|git/refs|\btag|\brelease`)

func (g *guard) script(text string) string {
	if g.depth > 8 {
		return unread("it nests shells deeper than the guard reads")
	}
	g.depth++
	defer func() { g.depth-- }()
	f, err := syntax.NewParser().Parse(strings.NewReader(text), "")
	if err != nil {
		if risky.MatchString(text) {
			return unread("the shell can't parse it")
		}
		return ""
	}
	why := ""
	syntax.Walk(f, func(n syntax.Node) bool {
		if call, ok := n.(*syntax.CallExpr); ok && why == "" {
			words := make([]word, len(call.Args))
			for i, a := range call.Args {
				words[i] = g.word(a)
			}
			why = g.command(words)
		}
		return why == ""
	})
	return why
}

func (g *guard) word(w *syntax.Word) word {
	var raw bytes.Buffer
	syntax.NewPrinter().Print(&raw, w)
	out := word{raw: raw.String(), ok: true}
	var b strings.Builder
	var parts func(ps []syntax.WordPart, quoted bool)
	parts = func(ps []syntax.WordPart, quoted bool) {
		for _, p := range ps {
			switch p := p.(type) {
			case *syntax.Lit:
				b.WriteString(unescape(p.Value, quoted))
			case *syntax.SglQuoted:
				b.WriteString(p.Value)
				out.ok = out.ok && !p.Dollar
			case *syntax.DblQuoted:
				parts(p.Parts, true)
			case *syntax.CmdSubst:
				s, ok := g.currentBranchOf(p)
				b.WriteString(s)
				out.ok = out.ok && ok
			default:
				out.ok = false
			}
		}
	}
	parts(w.Parts, false)
	out.s = b.String()
	return out
}

func unescape(s string, quoted bool) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && (!quoted || strings.IndexByte("$`\"\\\n", s[i+1]) >= 0) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// currentBranchOf reads the $( ) a Bot writes for the branch it is on, as git branch --show-current, and
// nothing else.
func (g *guard) currentBranchOf(c *syntax.CmdSubst) (string, bool) {
	if len(c.Stmts) != 1 {
		return "", false
	}
	call, ok := c.Stmts[0].Cmd.(*syntax.CallExpr)
	if !ok || len(c.Stmts[0].Redirs) > 0 {
		return "", false
	}
	var words []string
	for _, a := range call.Args {
		w := g.word(a)
		if !w.ok {
			return "", false
		}
		words = append(words, w.s)
	}
	switch strings.Join(words, " ") {
	case "git branch --show-current", "git rev-parse --abbrev-ref HEAD", "git symbolic-ref --short HEAD":
		return g.current(g.dir, g.lost)
	}
	return "", false
}

// wrapped are the commands that run the command after their own flags, with the flags that take a value.
var wrapped = map[string][]string{
	"sudo":    {"-u", "-g", "-C", "-D", "-h", "-p", "-r", "-t", "-U", "-T"},
	"exec":    {"-a"},
	"time":    nil,
	"nohup":   nil,
	"builtin": nil,
	"nice":    {"-n"},
	"timeout": {"-s", "-k"},
	"xargs":   {"-I", "-J", "-L", "-n", "-P", "-s", "-d", "-E", "-a", "-R", "-S"},
	"env":     {"-u", "-C", "-P", "-S"},
	"command": nil,
}

func (g *guard) command(w []word) string {
	for len(w) > 0 {
		if !w[0].ok {
			return ""
		}
		name, args := filepath.Base(w[0].s), w[1:]
		if valued, ok := wrapped[name]; ok {
			var flags []word
			flags, w = splitFlags(args, valued)
			switch name {
			case "command":
				if slices.ContainsFunc(flags, func(f word) bool { return f.s == "-v" || f.s == "-V" }) {
					return ""
				}
			case "timeout":
				w = w[min(1, len(w)):] // the duration
			case "env":
				for len(w) > 0 && w[0].ok && strings.Contains(w[0].s, "=") {
					w = w[1:]
				}
			case "xargs":
				// What xargs reads from its input lands after the command, or where -I's string is.
				w = append(slices.Clone(w), word{raw: "<input>"})
				if i := slices.IndexFunc(flags, func(f word) bool { return f.s == "-I" || f.s == "-J" }); i >= 0 && i+1 < len(flags) {
					for j := range w {
						if strings.Contains(w[j].s, flags[i+1].s) {
							w[j].ok = false
						}
					}
				}
			}
			continue
		}
		switch name {
		case "eval":
			return g.eval(args)
		case "bash", "sh", "zsh", "dash", "ksh":
			return g.shell(args)
		case "cd", "pushd":
			_, rest := splitFlags(args, nil)
			if len(rest) == 0 {
				g.lost = true
			} else {
				g.dir, g.lost = at(g.dir, g.lost, rest[0])
			}
		case "git":
			return g.gitCommand(args)
		case "gh":
			return g.gh(args)
		}
		return ""
	}
	return ""
}

// splitFlags is args' leading flags, and what follows them. A flag in valued takes the next word as its value.
func splitFlags(args []word, valued []string) (flags, rest []word) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !a.ok || a.s == "-" || !strings.HasPrefix(a.s, "-") && !strings.HasPrefix(a.s, "+") {
			return args[:i], args[i:]
		}
		if a.s == "--" {
			return args[:i], args[i+1:]
		}
		if slices.Contains(valued, a.s) {
			i++
		}
	}
	return args, nil
}

func (g *guard) eval(args []word) string {
	var text []string
	for _, a := range args {
		if !a.ok {
			if risky.MatchString(a.raw) {
				return unread("eval runs a word it can't expand")
			}
			return ""
		}
		text = append(text, a.s)
	}
	return g.script(strings.Join(text, " "))
}

// shell reads the script a shell is given with -c, in any group of flags (-lc, -ec).
func (g *guard) shell(args []word) string {
	c := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case !a.ok:
			if c && risky.MatchString(a.raw) {
				return unread("the shell runs a script it can't expand")
			}
			return ""
		case a.s == "-o" || a.s == "+o" || a.s == "-O" || a.s == "+O" || a.s == "--rcfile" || a.s == "--init-file":
			i++
		case strings.HasPrefix(a.s, "--"):
		case len(a.s) > 1 && (a.s[0] == '-' || a.s[0] == '+'):
			c = c || a.s[0] == '-' && strings.Contains(a.s, "c")
		case c:
			return g.script(a.s)
		default:
			return "" // a script file
		}
	}
	return ""
}

// at is the folder dir moves to for v, lost when v can't be read.
func at(dir string, lost bool, v word) (string, bool) {
	switch {
	case !v.ok || v.s == "-" || strings.HasPrefix(v.s, "~"):
		return "", true
	case filepath.IsAbs(v.s):
		return filepath.Clean(v.s), false
	default:
		return filepath.Join(dir, v.s), lost
	}
}

// current is the branch checked out in dir when the command reaches it.
func (g *guard) current(dir string, lost bool) (string, bool) {
	if lost {
		return "", false
	}
	if b, ok := g.branches[dir]; ok {
		return b.s, b.ok
	}
	if g.git.Branch == nil {
		return "", false
	}
	b := g.git.Branch(dir)
	return b, b != ""
}

func (g *guard) gitCommand(args []word) string {
	dir, lost := g.dir, g.lost
	config := false
	for len(args) > 0 && args[0].ok && strings.HasPrefix(args[0].s, "-") {
		a := args[0].s
		args = args[1:]
		flag, value, eq := strings.Cut(a, "=")
		switch flag {
		case "-C", "--git-dir", "--work-tree":
			v := word{s: value, ok: true}
			if !eq {
				if len(args) == 0 {
					return ""
				}
				v, args = args[0], args[1:]
			}
			dir, lost = at(dir, lost, v)
		case "-c", "--config-env", "--namespace", "--super-prefix":
			if !eq && len(args) > 0 {
				key := strings.ToLower(args[0].s)
				config = config || !args[0].ok || strings.HasPrefix(key, "push.") || strings.HasPrefix(key, "remote.") || strings.HasPrefix(key, "alias.")
				args = args[1:]
			}
		}
	}
	if len(args) == 0 || !args[0].ok {
		return ""
	}
	switch args[0].s {
	case "push":
		if config {
			return unread("it sets push or remote config for this push")
		}
		return g.push(args[1:], dir, lost)
	case "switch", "checkout":
		g.switched(args[0].s, args[1:], dir, lost)
	}
	return ""
}

// switched notes the branch a git switch or checkout leaves in dir.
func (g *guard) switched(verb string, args []word, dir string, lost bool) {
	if lost {
		return
	}
	var pos []word
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case !a.ok:
			pos = append(pos, a)
		case a.s == "--":
			return // paths: no branch moves
		case slices.Contains([]string{"-c", "-C", "-b", "-B", "--create", "--force-create", "--orphan"}, a.s) && i+1 < len(args):
			g.branches[dir] = args[i+1]
			return
		case a.s == "--detach" || a.s == "-d":
			g.branches[dir] = word{}
			return
		case !strings.HasPrefix(a.s, "-"):
			pos = append(pos, a)
		}
	}
	if len(pos) > 0 && (verb == "switch" || len(pos) == 1) {
		g.branches[dir] = pos[0]
	}
}

func (g *guard) push(args []word, dir string, lost bool) string {
	var pos []word
	flags := true
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case !a.ok || !flags || !strings.HasPrefix(a.s, "-"):
			pos = append(pos, a)
		case a.s == "--":
			flags = false
		case a.s == "--all" || a.s == "--branches" || a.s == "--mirror":
			return denyMain
		case a.s == "--tags" || a.s == "--follow-tags":
			return denyTag
		case slices.Contains([]string{"--repo", "-o", "--push-option", "--receive-pack", "--exec"}, a.s):
			i++
		}
	}
	if len(pos) <= 1 {
		branch, ok := g.current(dir, lost)
		switch {
		case !ok:
			return unread("it can't tell which branch is checked out where the push runs")
		case isMain(branch):
			return denyMain
		case g.git.PushesTo != nil && isMain(g.git.PushesTo(dir, branch)):
			return denyMain
		}
		return ""
	}
	if len(pos) > 2 && pos[1].ok && pos[1].s == "tag" {
		return denyTag // git push origin tag v1
	}
	for _, ref := range pos[1:] {
		if !ref.ok {
			return unread("the push's refspec " + ref.raw + " holds a variable or $( )")
		}
		spec := strings.TrimPrefix(ref.s, "+")
		if spec == ":" || strings.Contains(spec, "*") {
			return denyMain // matching and wildcard refspecs reach main too
		}
		src, dst, _ := strings.Cut(spec, ":")
		dst = cmp.Or(dst, src)
		if isTagRef(src) || isTagRef(dst) {
			return denyTag
		}
		if dst == "HEAD" || dst == "@" {
			branch, ok := g.current(dir, lost)
			if !ok {
				return unread("it can't tell which branch " + dst + " is where the push runs")
			}
			dst = branch
		}
		if isMain(dst) {
			return denyMain
		}
		// A bare name is a tag's name when the push's folder holds that tag: git then sends it under refs/tags.
		for _, side := range []string{src, dst} {
			if side == "" || side == "HEAD" || side == "@" || strings.HasPrefix(side, "refs/") || strings.HasPrefix(side, "heads/") {
				continue
			}
			tag, ok := g.tag(dir, lost, side)
			if !ok {
				return unread("it can't tell whether " + side + " is a tag where the push runs")
			}
			if tag {
				return denyTag
			}
		}
	}
	return ""
}

// tag tells whether name is a tag in dir, and not ok when the guard can't ask.
func (g *guard) tag(dir string, lost bool, name string) (tag, ok bool) {
	if lost || g.git.Tag == nil {
		return false, false
	}
	return g.git.Tag(dir, name)
}

func isMain(ref string) bool {
	ref = strings.TrimPrefix(ref, "refs/")
	ref = strings.TrimPrefix(ref, "heads/")
	return ref == "main" || ref == "master"
}

// isTagRef is a refspec side written out as a tag's ref, as refs/tags/v1 or tags/v1.
func isTagRef(ref string) bool {
	return strings.HasPrefix(strings.TrimPrefix(ref, "refs/"), "tags/")
}

var (
	mergeMutation  = regexp.MustCompile(`mergePullRequest|enablePullRequestAutoMerge|mergeBranch|enqueuePullRequest`)
	refMutation    = regexp.MustCompile(`\bupdateRefs?\b`)
	mergeEndpoint  = regexp.MustCompile(`(^|/)pulls/[^/]+/merge$|(^|/)merges$`)
	mainRef        = regexp.MustCompile(`(^|/)git/refs/heads/(main|master)$`)
	dispatch       = regexp.MustCompile(`(^|/)actions/workflows/[^/]+/dispatches$`)
	productionWord = regexp.MustCompile(`(?i)(^|[^a-z])prod`)
	tagEndpoint    = regexp.MustCompile(`(^|/)(releases|git/tags|git/refs/tags)($|/)`)
	refsEndpoint   = regexp.MustCompile(`(^|/)git/refs$`)
)

func (g *guard) gh(args []word) string {
	var pos []int
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a.ok && (a.s == "-R" || a.s == "--repo"):
			i++
		case !a.ok || !strings.HasPrefix(a.s, "-"):
			pos = append(pos, i)
		}
	}
	if len(pos) < 2 {
		return ""
	}
	area, verb := args[pos[0]], args[pos[1]]
	if !area.ok || !verb.ok {
		if risky.MatchString(area.raw + " " + verb.raw) {
			return unread("gh is given a command it can't expand")
		}
		return ""
	}
	switch {
	case area.s == "pr" && verb.s == "merge":
		return denyMerge
	case area.s == "release" && slices.Contains([]string{"create", "edit", "upload", "delete", "delete-asset"}, verb.s):
		return denyTag
	case area.s == "workflow" && verb.s == "run":
		return workflowRun(args[pos[1]+1:])
	case area.s == "api":
		return g.api(args[pos[0]+1:])
	case area.s == "alias" && verb.s == "set" && len(pos) >= 4:
		// An alias runs later under another name, so what it expands to is read now.
		if x := args[pos[3]]; !x.ok {
			return unread("the alias expands to a word it can't read")
		} else if script, ok := strings.CutPrefix(x.s, "!"); ok {
			return g.script(script)
		} else {
			return g.script("gh " + x.s)
		}
	}
	return ""
}

func workflowRun(args []word) string {
	for i, a := range args {
		if !a.ok {
			return unread("the workflow run is given " + a.raw)
		}
		if productionWord.MatchString(a.s) {
			return denyProduction
		}
		if ref, ok := strings.CutPrefix(a.s, "--ref="); ok && isMain(ref) || (a.s == "--ref" || a.s == "-r") && i+1 < len(args) && isMain(args[i+1].s) {
			return denyProduction
		}
	}
	return ""
}

// apiValued are gh api's flags that take the next word as their value.
var apiValued = []string{"-X", "--method", "-f", "--raw-field", "-F", "--field", "-H", "--header", "--input", "-q", "--jq", "-t", "--template", "--hostname", "--cache", "-p", "--preview"}

// api reads gh api's endpoint, method and GraphQL query.
func (g *guard) api(args []word) string {
	var endpoint *word
	method, fields, tagged := "", false, false
	var queries []word
	for i := 0; i < len(args); i++ {
		a := args[i]
		flag, value, eq := strings.Cut(a.s, "=")
		val := word{s: value, raw: value, ok: a.ok}
		if a.ok && !eq && slices.Contains(apiValued, flag) {
			if i+1 >= len(args) {
				break
			}
			i++
			val = args[i]
		}
		switch {
		case endpoint == nil && (!a.ok || !strings.HasPrefix(a.s, "-")):
			endpoint = &args[i]
		case flag == "-X" || flag == "--method":
			method = strings.ToUpper(val.s)
		case flag == "-f" || flag == "--raw-field" || flag == "-F" || flag == "--field":
			fields = true
			k, v, _ := strings.Cut(val.s, "=")
			file, isFile := strings.CutPrefix(v, "@")
			switch {
			case k != "query":
			case !val.ok:
				queries = append(queries, word{raw: val.raw})
			case isFile && (flag == "-F" || flag == "--field"):
				queries = append(queries, word{raw: file})
			default:
				queries = append(queries, word{s: v, ok: true})
			}
		case flag == "--input":
			fields = true
			in := val.s
			if !val.ok {
				in = val.raw
			}
			queries = append(queries, word{raw: in})
		}
		if mergeMutation.MatchString(a.s) || mergeMutation.MatchString(val.s) {
			return denyMerge
		}
		tagged = tagged || strings.Contains(val.s, "refs/tags/")
	}
	if endpoint == nil {
		return ""
	}
	if !endpoint.ok {
		if risky.MatchString(endpoint.raw) || strings.Contains(endpoint.raw, "graphql") {
			return unread("the API endpoint " + endpoint.raw + " holds a variable or $( )")
		}
		return ""
	}
	path, _, _ := strings.Cut(strings.TrimPrefix(endpoint.s, "/"), "?")
	if method == "" && fields {
		method = "POST"
	}
	switch {
	case mergeEndpoint.MatchString(path):
		return denyMerge
	case mainRef.MatchString(path) && method != "" && method != "GET":
		return denyMain
	case dispatch.MatchString(path):
		return denyProduction
	case method != "" && method != "GET" && (tagEndpoint.MatchString(path) || refsEndpoint.MatchString(path) && tagged):
		return denyTag
	case path != "graphql":
		return ""
	}
	for _, q := range queries {
		text := q.s
		if !q.ok {
			b, ok := g.read(q.raw)
			if !ok {
				return unread("it can't read the GraphQL query from " + q.raw)
			}
			text = b
		}
		if mergeMutation.MatchString(text) {
			return denyMerge
		}
		if refMutation.MatchString(text) {
			return denyMain
		}
	}
	return ""
}

// read is the file a command names, as it would find it.
func (g *guard) read(name string) (string, bool) {
	if name == "" || name == "-" || strings.ContainsAny(name, "$`") {
		return "", false
	}
	if !filepath.IsAbs(name) {
		if g.lost {
			return "", false
		}
		name = filepath.Join(g.dir, name)
	}
	b, err := os.ReadFile(name)
	return string(b), err == nil
}

// Hook is the guard as a PreToolUse hook: what it prints for the hook's input, or nothing to let the call
// go on as if there were no hook. Input it can't read is let through.
func Hook(input []byte, s Session) []byte {
	var c Call
	if json.Unmarshal(input, &c) != nil {
		return nil
	}
	why := Guard(c, s)
	if why == "" {
		return nil
	}
	out, _ := json.Marshal(map[string]any{"hookSpecificOutput": map[string]string{
		"hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": why,
	}})
	return out
}
