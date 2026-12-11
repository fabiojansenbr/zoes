package launch

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"os/user"
	"slices"
	"strings"
	"time"

	"pocketd/internal/config"
	"pocketd/internal/envdir"
	"pocketd/internal/idlestop"
)

// boatCredentialVars are what Boat's Agents & Proxying sets for Claude, in login shells only.
var boatCredentialVars = []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL", "CLAUDE_CODE_OAUTH_TOKEN"}

// boatShellWait bounds the login shell, since a session waits on it to start.
const boatShellWait = 10 * time.Second

// hasOwnLogin is whether env gives the agent a login of its own, which Boat's credential must not replace.
func hasOwnLogin(env []string) bool {
	return envdir.Value(env, "CLAUDE_CONFIG_DIR") != "" || slices.ContainsFunc(boatCredentialVars, func(k string) bool { return envdir.Value(env, k) != "" })
}

// withBoatCredential is env with the credential in printed, NUL-separated KEY=VALUE as boatCredential prints it,
// added unless env already holds a login of its own.
func withBoatCredential(env []string, printed []byte) []string {
	if hasOwnLogin(env) {
		return env
	}
	out := slices.Clone(env)
	for _, kv := range bytes.Split(printed, []byte{0}) {
		k, v, ok := bytes.Cut(kv, []byte("="))
		if ok && len(v) > 0 && slices.Contains(boatCredentialVars, string(k)) {
			out = append(out, string(kv))
		}
	}
	return out
}

// boatCredential prints boatCredentialVars as a clean login shell sets them, so what pocketd's own env holds
// doesn't stand in for Boat's. Its output is the credential: never log it.
func boatCredential(ctx context.Context, home string) []byte {
	ctx, cancel := context.WithTimeout(ctx, boatShellWait)
	defer cancel()
	name := os.Getenv("USER")
	if u, err := user.Current(); err == nil {
		name = u.Username
	}
	script := `for k in ` + strings.Join(boatCredentialVars, " ") + `; do v=${!k}; if [ -n "$v" ]; then printf '%s=%s\0' "$k" "$v"; fi; done`
	cmd := exec.CommandContext(ctx, "env", "-i", "HOME="+home, "USER="+name, "PATH=/usr/local/bin:/usr/bin:/bin", "bash", "-lc", script)
	cmd.Dir = home
	out, _ := cmd.Output()
	return out
}

// BoatEnv is env for a session of provider, new or resumed. On a Boat machine, Claude gets the credential Boat keeps
// for it.
func BoatEnv(env []string, provider string) []string {
	if provider != "claude" || hasOwnLogin(env) {
		return env
	}
	if _, ok := idlestop.Load(config.Home()); !ok {
		return env
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return env
	}
	return withBoatCredential(env, boatCredential(context.Background(), home))
}
