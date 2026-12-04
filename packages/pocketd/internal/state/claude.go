package state

import (
	"strings"

	"pocketd/internal/bots"
)

func parseClaude(argv []string) Launch {
	var mode, model, effort, agent string
	var bypass bool
	scan(argv,
		map[string]*string{"--model": &model, "--permission-mode": &mode, "--effort": &effort, "--agent": &agent},
		map[string]*bool{"--dangerously-skip-permissions": &bypass},
		nil)
	l := Launch{Access: "ask", Model: model, Effort: effort, Bot: botOf(argv, agent)}
	switch {
	case bypass:
		l.Access = "full"
	case mode == "":
		l.Access = "settings"
	default:
		l = Mode(l, mode)
	}
	return l
}

// botOf is the Bot a claude runs as: the Software house agent it was started with, in the Team whose folder
// it was given. nil for any other agent.
func botOf(argv []string, agent string) *bots.Bot {
	role, ok := strings.CutPrefix(agent, bots.Plugin+":")
	r, err := bots.ParseRole(role)
	if !ok || err != nil {
		return nil
	}
	b := &bots.Bot{Role: r}
	for _, dir := range values(argv, "--add-dir") {
		if id, ok := bots.TeamIn(dir); ok {
			b.Team = id
		}
	}
	return b
}

// values are every value argv gives flag before "--", as --flag value or --flag=value.
func values(argv []string, flag string) []string {
	var out []string
	for i := 1; i < len(argv) && argv[i] != "--"; i++ {
		if v, ok := strings.CutPrefix(argv[i], flag+"="); ok {
			out = append(out, v)
		} else if argv[i] == flag && i+1 < len(argv) {
			i++
			out = append(out, argv[i])
		}
	}
	return out
}

var accesses = map[string]string{"default": "ask", "acceptEdits": "edits", "auto": "auto", "bypassPermissions": "full"}

// PermissionMode is the claude permission_mode that Mode reads back as access.
func PermissionMode(access string) string {
	for mode, a := range accesses {
		if a == access {
			return mode
		}
	}
	return ""
}

// Mode applies a claude permission_mode; one it doesn't know leaves l as it was.
func Mode(l Launch, permissionMode string) Launch {
	access, ok := accesses[permissionMode]
	switch {
	case permissionMode == "plan":
		l.Plan = true
	case ok:
		l.Access, l.Plan = access, false
	}
	return l
}
