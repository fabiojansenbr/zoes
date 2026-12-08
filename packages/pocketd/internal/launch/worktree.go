package launch

import (
	"path/filepath"
	"pocketd/internal/machine"
	"slices"
	"strconv"
	"strings"

	"pocketd/internal/daemon"
	"pocketd/internal/gitcmd"
	"pocketd/internal/proto"
	"pocketd/internal/shellenv"
	"pocketd/internal/terminal"
	"pocketd/internal/worktree"
)

// NewWorktree is a worktree.create: a Worktree named Name from Base, or on
// Branch, or on pull request PR; at most one of the three.
type NewWorktree struct {
	Project, Name, Base, Branch string
	PR                          int
	// Setup runs the project's setup in a new Terminal of the Worktree; nil runs it, except for a non-owner on a Base,
	// Branch or PR it picked.
	Setup *bool
}

type Made struct {
	Path, Branch string
	// Terminal runs the setup; "" when there was none to run.
	Terminal string
}

// built is a worktree.create's outcome, kept for a retry of it.
type built struct {
	made Made
	fail *Failure
}

// setupOnlyHere is why a phone's worktree on a base, branch or PR it picked gets no setup: the setup runs in the new
// checkout, so whatever script it names would be the picked commit's.
var setupOnlyHere = "Setup runs only for checkouts your " + machine.Word + " picks"

// Worktree makes a Worktree as agent.create's checkout.new does, with the
// same steps, copy and setup, but no agent. The setup runs in a login shell
// in a new Terminal there, which stays open once it ends; Worktree doesn't
// wait for it. A Worktree already on Branch is returned as it is. A retry of
// the same request joins the first and gets its outcome, but not its progress.
func (l *Launcher) Worktree(w Who, requestID string, n NewWorktree, progress func(step, note string)) (Made, *Failure) {
	x, fresh := l.trees.take(w.Key+"\x00"+requestID, n)
	if x == nil {
		return Made{}, fail("duplicate", "This request was already sent with a different spec")
	}
	if !fresh {
		<-x.done
		b := l.trees.outcome(x)
		return b.made, b.fail
	}
	m, fl := l.worktree(w, n, progress)
	l.trees.finish(x, built{m, fl})
	return m, fl
}

func (l *Launcher) worktree(w Who, n NewWorktree, progress func(step, note string)) (Made, *Failure) {
	progress(proto.StepPrepare, "")
	f := l.reg.Load()
	if !slices.Contains(f.Projects, n.Project) {
		return Made{}, fail("unknown_project", "This project isn't on your "+machine.Word+" anymore")
	}
	picked := !w.Owner && (n.Base != "" || n.Branch != "" || n.PR != 0)
	if picked && n.Setup != nil && *n.Setup {
		return Made{}, fail("access_not_allowed", setupOnlyHere)
	}
	spec := proto.LaunchSpec{Project: n.Project, Checkout: proto.Checkout{New: &proto.NewWorktree{Name: n.Name, Base: n.Base, Branch: n.Branch, Setup: n.Setup}}}
	if n.PR != 0 {
		spec.Checkout.New.PR = strconv.Itoa(n.PR)
	}
	env := l.d.LoginEnv()
	path, setup, fl := l.checkout(w, f, spec, env, progress)
	if fl != nil {
		return Made{}, fl
	}
	if n.Branch == "" && n.PR == 0 && l.Names != nil {
		// A deleted Worktree's name would otherwise stick to the new one at its path.
		l.Names.Forget(path)
	}
	m := Made{Path: path, Branch: currentBranch(path)}
	if setup == "" {
		return m, nil
	}
	if picked {
		progress(proto.StepSetup, setupOnlyHere)
		return m, nil
	}
	progress(proto.StepSetup, "")
	origin := "desktop"
	if !w.Owner {
		origin = "phone"
	}
	id := terminal.NewID()
	shell := shellOf(env)
	t, err := l.d.Terminals.Spawn(terminal.Spec{ID: id, Cmd: shell, Args: SetupArgs(shell, setup), Cwd: path,
		Env: worktree.ScriptEnv(l.d.Env(l.d.GhEnv(env, path), id, ""), n.Project, path), Cols: 100, Rows: 30, Origin: origin})
	if err != nil {
		progress(proto.StepSetup, "Couldn't start the setup: "+err.Error())
		return m, nil
	}
	m.Terminal = t.Info().ID
	return m, nil
}

// SetupArgs are shell's arguments that run setup, then stay a login shell
// whatever setup did, so its output can be read.
func SetupArgs(shell, setup string) []string {
	if shellenv.PowerShell(shell) {
		return []string{"-NoLogo", "-NoExit", "-Command", setup}
	}
	if filepath.Base(shell) == "fish" {
		return []string{"-l", "-c", "begin\n" + setup + "\nend\nexec " + daemon.ShellQuote(shell) + " -l"}
	}
	return []string{"-l", "-c", "(\n" + setup + "\n)\nexec " + daemon.ShellQuote(shell) + " -l"}
}

func currentBranch(path string) string {
	out, _ := gitcmd.Command("-C", path, "branch", "--show-current").Output()
	return strings.TrimSpace(string(out))
}
