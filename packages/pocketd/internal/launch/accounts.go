package launch

import (
	"context"
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"pocketd/internal/machine"
	"slices"
	"time"

	"pocketd/internal/accounts"
	"pocketd/internal/ops"
	"pocketd/internal/providers"
	"pocketd/internal/shellenv"
)

// Accounts answers an accounts.* op; Key is the provider and ID the account.
// A switch names its agent in Text; autoswitch is "on" or "off" there.
func (l *Launcher) Accounts(ctx context.Context, m ops.Msg) ops.Msg {
	s := l.d.Accounts
	if s == nil {
		return ops.Msg{Ev: "error", Error: "accounts unsupported"}
	}
	var err error
	switch m.Op {
	case "accounts.usage":
		s.Refresh(ctx, m.ID)
	case "accounts.signin":
		return l.signIn(m.Key, m.ID)
	case "accounts.rename":
		err = s.Rename(m.Key, m.ID, m.Text)
	case "accounts.default":
		err = s.SetDefault(m.Key, m.ID)
	case "accounts.switch":
		err = l.d.Switch(m.Text, m.ID)
	case "accounts.autoswitch":
		err = s.SetAutoSwitch(m.Text == "on")
	case "accounts.signout":
		var id string
		if id, err = s.Resolve(m.Key, m.ID); err == nil {
			err = l.signOut(m.Key, id)
		}
	case "accounts.remove":
		if !s.Dismiss(m.ID) {
			err = s.Remove(m.Key, m.ID, l.d.Running(m.Key, m.ID), func() { l.signOut(m.Key, m.ID) })
		}
	}
	if err != nil {
		return ops.Msg{Ev: "error", Error: err.Error()}
	}
	auto := s.AutoSwitch()
	return ops.Msg{Ev: "accounts", Accounts: s.List(l.d.Running), AutoSwitch: &auto}
}

// Projectless says project stands for a session with no project yet, whose new
// folder holds no skills of its own: the user's home, unless it is a project,
// or a bot's own folder (state/bots/<id>), where every bot's Home chat runs.
func (l *Launcher) Projectless(project string) bool {
	if l.botFolder(project) {
		return true
	}
	home, _ := os.UserHomeDir()
	return home != "" && project == home && !slices.Contains(l.reg.Load().Projects, project)
}

// botFolder says project is a bot's own folder, state/bots/<id>.
func (l *Launcher) botFolder(project string) bool {
	return l.Bots.State != "" && filepath.Dir(filepath.Clean(project)) == filepath.Join(l.Bots.State, "bots")
}

// ConfigDir is where provider keeps the config of the account a new session
// in project would run on, account being the one it names; "" for a provider
// pocketd keeps no accounts of, and for Antigravity, whose folder holds no
// skills where the others' do.
func (l *Launcher) ConfigDir(provider, account, project string) (string, error) {
	f := l.reg.Load()
	if !slices.Contains(f.Projects, project) && !l.Projectless(project) {
		return "", errors.New("This project isn't on your " + machine.Word + " anymore")
	}
	if !accounts.Managed(provider) || provider == providers.Antigravity.ID {
		return "", nil
	}
	if l.d.Accounts == nil {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, "."+provider), nil
	}
	id, err := l.d.Accounts.Resolve(provider, l.pick(provider, account, f.Repos[project].Accounts[provider]))
	if err != nil {
		return "", err
	}
	return l.d.Accounts.Dir(provider, id), nil
}

// signIn opens a Terminal running provider's login for account id, or for a
// new account when id is "". The account is kept once the Terminal ends.
func (l *Launcher) signIn(provider, id string) ops.Msg {
	s := l.d.Accounts
	env := l.d.LoginEnv()
	exe, ok := l.find(provider, env)
	if !ok {
		return ops.Msg{Ev: "error", Error: provider + " isn't installed on this machine"}
	}
	login := loginArgv(provider, exe)
	if login == nil {
		return ops.Msg{Ev: "error", Error: provider + " signs in from its own session"}
	}
	var err error
	// A provider pocketd keeps no accounts of has only its own login to sign in.
	if id == "" && !accounts.Managed(provider) {
		id = accounts.BuiltIn
	}
	added := id == ""
	if added {
		id, err = s.Add(provider)
	} else {
		_, err = s.Resolve(provider, id)
	}
	if err != nil {
		return ops.Msg{Ev: "error", Error: err.Error()}
	}
	home, _ := os.UserHomeDir()
	if provider == providers.Antigravity.ID {
		if !added {
			if err := s.AgyLogsIn(); err != nil {
				if id != accounts.BuiltIn {
					return ops.Msg{Ev: "error", Error: err.Error()}
				}
				login = []string{exe}
			}
		}
		// agy writes its own config on its first run, which nothing then replaces with the user's.
		if err := s.Share(provider, id); err != nil {
			log.Printf("accounts: sharing %s config with %s: %v", provider, id, err)
		}
	}
	account := s.Env(provider, id)
	argv := inAccount(shellenv.LoginShell(), accounts.Argv(provider, login, account), account)
	t, err := l.d.Spawn(ops.Msg{Cmd: argv[0], Args: argv[1:], Cwd: home, Env: slices.Concat(env, account), Cols: 100, Rows: 30, SignIn: true})
	if err != nil {
		s.Finish(provider, id, func() {})
		return ops.Msg{Ev: "error", Error: err.Error()}
	}
	go func() {
		<-t.Done()
		s.Finish(provider, id, func() { l.signOut(provider, id) })
	}()
	return ops.Msg{Ev: "spawned", ID: t.Info().ID, Text: id}
}

// loginArgv is nil for a provider with no command that signs it in.
func loginArgv(provider, exe string) []string {
	if c := clis[provider]; c != nil {
		return c.login(exe)
	}
	return nil
}

// signOut runs provider's own logout on account id, which also drops its
// Keychain item. It fails only for a CLI too old to have one, or of a version
// pocketd can't read.
func (l *Launcher) signOut(provider, id string) error {
	env := l.d.LoginEnv()
	exe, ok := l.find(provider, env)
	c := clis[provider]
	if !ok || c == nil {
		return nil
	}
	argv := c.logout(exe)
	if argv == nil {
		return nil
	}
	if provider == providers.Antigravity.ID {
		if err := l.d.Accounts.AgyLogsIn(); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	account := l.d.Accounts.Env(provider, id)
	argv = inAccount(shellenv.LoginShell(), accounts.Argv(provider, argv, account), account)
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env = slices.Concat(env, account)
	if cmd.Run() == nil {
		l.d.Accounts.SignedOut(provider, id)
	}
	return nil
}

// inAccount is InShell with account's env set by the shell itself, after
// the rc files it reads, which could point the CLI at another folder.
func inAccount(shell string, argv, account []string) []string {
	pre := preamble(shell, account)
	if shellenv.PowerShell(shell) {
		return []string{shell, "-NoLogo", "-Command", pre + shellenv.PSCommandIn(shell, argv)}
	}
	if filepath.Base(shell) == "fish" {
		return append([]string{shell, "-c", pre + "$argv"}, argv...)
	}
	return append([]string{shell, "-c", pre + `"$@"`, shell}, argv...)
}
