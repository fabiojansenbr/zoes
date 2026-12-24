package launch

import (
	"path/filepath"
	"strings"

	"pocketd/internal/accounts"
	"pocketd/internal/daemon"
	"pocketd/internal/ghapp"
	"pocketd/internal/shellenv"
)

// Wrap is the shell's argument list: setup, then argv, then a login shell.
// Either exit is reported through `pocketd hook exit` while the Terminal
// still shows its output; a Terminal's screen is gone once it closes. A setup
// that passes is reported too, before the agent starts. Setup runs in the
// shell itself, so what it exports reaches the agent; an exit trap reports a
// setup that calls exit. argv[0] may name a shell function (resolve), which
// the shell runs as the user's terminal would. account is a managed
// account's env, set after the user's rc files ran, with the keys that would
// sign the agent in as someone else unset; nil leaves the env alone.
func Wrap(shell, exe, setup string, argv, account []string) []string {
	return wrap(shell, exe, setup, argv, account, ghapp.Env{})
}

// wrap is Wrap for a Bot, whose GitHub env the shell sets after the account's.
func wrap(shell, exe, setup string, argv, account []string, github ghapp.Env) []string {
	pre := preamble(shell, account) + botEnv(shell, github)
	post := ""
	if left := accounts.AgentOnly(account); left != nil {
		post = unsets(shell, left)
	}
	if shellenv.PowerShell(shell) {
		return wrapPowerShell(shell, exe, setup, argv, pre, post)
	}
	hook := daemon.ShellQuote(exe) + " hook exit"
	if filepath.Base(shell) == "fish" {
		script := ""
		if setup != "" {
			script = "function pocket_setup_exit --on-event fish_exit; " + hook + " setup $status; end\nbegin\n" + setup + "\nend; or exit\nfunctions -e pocket_setup_exit\n" + hook + " setup 0\n"
		}
		script += pre + "$argv; set s $status; " + post + hook + " agent $s; exec " + daemon.ShellQuote(shell) + " -l"
		return append([]string{"-l", "-c", script}, argv...)
	}
	script := ""
	if setup != "" {
		script = "pocket_setup_exit() { " + hook + " setup $1; }\ntrap 'pocket_setup_exit $?' EXIT\n{\n" + setup + "\n} || exit\ntrap - EXIT\n" + hook + " setup 0\n"
	}
	script += pre + `"$@"; s=$?; ` + post + hook + " agent $s; exec " + daemon.ShellQuote(shell) + " -l"
	return append([]string{"-l", "-c", script, shell}, argv...)
}

// wrapPowerShell is Wrap for PowerShell, whose -NoExit leaves the shell
// running after the script. A setup that calls exit goes unreported.
func wrapPowerShell(shell, exe, setup string, argv []string, pre, post string) []string {
	hook := "& " + shellenv.PSQuote(exe) + " hook exit"
	// $? is false after a native command exits non-zero; a cmdlet sets no code.
	status := "$s = if ($?) { 0 } elseif ($LASTEXITCODE) { $LASTEXITCODE } else { 1 }; "
	script := ""
	if setup != "" {
		script = setup + "\n" + status + "if ($s) { " + hook + " setup $s; exit $s }\n" + hook + " setup 0\n"
	}
	script += pre + shellenv.PSCommandIn(shell, argv) + "; " + status + post + hook + " agent $s"
	return []string{"-NoLogo", "-NoExit", "-Command", script}
}

// preamble is shell's script that unsets the keys in accounts.Unset and
// exports account's env; "" for nil.
func preamble(shell string, account []string) string {
	if account == nil {
		return ""
	}
	return unsets(shell, accounts.Unset) + exports(shell, account)
}

// botEnv is shell's script that unsets env.Unset and exports env.Set; "" for none.
func botEnv(shell string, env ghapp.Env) string {
	script := ""
	if len(env.Unset) > 0 {
		script = unsets(shell, env.Unset)
	}
	return script + exports(shell, env.Set)
}

func unsets(shell string, keys []string) string {
	switch {
	case shellenv.PowerShell(shell):
		return "Remove-Item Env:" + strings.Join(keys, ", Env:") + " -ErrorAction SilentlyContinue\n"
	case filepath.Base(shell) == "fish":
		return "set -e " + strings.Join(keys, " ") + "\n"
	}
	return "unset " + strings.Join(keys, " ") + "\n"
}

func exports(shell string, env []string) string {
	set := func(k, v string) string { return "export " + k + "=" + daemon.ShellQuote(v) + "\n" }
	if shellenv.PowerShell(shell) {
		set = func(k, v string) string { return "$env:" + k + " = " + shellenv.PSQuote(v) + "\n" }
	} else if filepath.Base(shell) == "fish" {
		set = func(k, v string) string { return "set -gx " + k + " " + daemon.ShellQuote(v) + "\n" }
	}
	script := ""
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		script += set(k, v)
	}
	return script
}

// InShell runs argv through shell, so a shell function named argv[0] runs.
func InShell(shell string, argv []string) []string {
	if shellenv.PowerShell(shell) {
		return []string{shell, "-NoLogo", "-Command", shellenv.PSCommandIn(shell, argv)}
	}
	if filepath.Base(shell) == "fish" {
		return append([]string{shell, "-c", "$argv"}, argv...)
	}
	return append([]string{shell, "-c", `"$@"`, shell}, argv...)
}
