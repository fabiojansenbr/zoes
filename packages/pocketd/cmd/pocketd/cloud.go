package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"pocketd/internal/cloud"
	"pocketd/internal/lock"
	"pocketd/internal/ops"
	"pocketd/internal/reach"
	"pocketd/internal/state"
	"pocketd/internal/statedb"
)

// loginTick and loginClock are how often login checks the daemon, and how a login in this process waits; tests
// shorten both.
var (
	loginTick  = time.Second
	loginClock cloud.Clock
)

func cloudAPI() string {
	if api := os.Getenv("ZOES_API"); api != "" {
		return api
	}
	return cloud.DefaultAPI
}

func opsCloud(st cloud.Status) *ops.Cloud {
	out := &ops.Cloud{SignedIn: st.SignedIn, API: st.API, DeviceID: st.DeviceID, Error: st.Error}
	if st.Pending != nil {
		out.Pending = &ops.CloudPending{UserCode: st.Pending.UserCode, VerificationURI: st.Pending.VerificationURI, VerificationURIComplete: st.Pending.VerificationURIComplete, ExpiresAt: st.Pending.ExpiresAt}
	}
	return out
}

// cloudOps answers the cloud.* ops of `pocketd login` and `logout` for the daemon that owns pocketd.db.
func cloudOps(svc *cloud.Service) func(ctx context.Context, m ops.Msg) ops.Msg {
	return func(ctx context.Context, m ops.Msg) ops.Msg {
		var err error
		switch m.Op {
		case "cloud.login":
			_, err = svc.Login(ctx, m.Text, m.Force)
		case "cloud.logout":
			err = svc.Logout(ctx)
		case "cloud.cancel":
			svc.Cancel()
		}
		st, serr := svc.Status()
		if err == nil {
			err = serr
		}
		if err != nil {
			return ops.Msg{Ev: "error", ID: m.ID, Error: err.Error()}
		}
		return ops.Msg{Ev: "cloud", ID: m.ID, Cloud: opsCloud(st)}
	}
}

// loginSide is where a login runs: the daemon that owns pocketd.db when one is up, else this process, holding the
// lock so the database keeps one writer.
type loginSide interface {
	Status() (*ops.Cloud, error)
	Login(api string, force bool) (*ops.Cloud, error)
	Cancel()
}

type viaDaemon struct{ sock string }

func (d viaDaemon) call(req ops.Msg) (*ops.Cloud, error) {
	m, err := call(d.sock, req)
	if err != nil {
		return nil, err
	}
	return m.Cloud, nil
}

func (d viaDaemon) Status() (*ops.Cloud, error) { return d.call(ops.Msg{Op: "cloud.status"}) }
func (d viaDaemon) Login(api string, force bool) (*ops.Cloud, error) {
	return d.call(ops.Msg{Op: "cloud.login", Text: api, Force: force})
}
func (d viaDaemon) Cancel() { d.call(ops.Msg{Op: "cloud.cancel"}) }

type inProcess struct{ svc *cloud.Service }

func (p inProcess) Status() (*ops.Cloud, error) {
	st, err := p.svc.Status()
	return opsCloud(st), err
}

func (p inProcess) Login(api string, force bool) (*ops.Cloud, error) {
	if _, err := p.svc.Login(context.Background(), api, force); err != nil {
		return nil, err
	}
	return p.Status()
}

func (p inProcess) Cancel() { p.svc.Cancel() }

// withCloudStore runs f on the store of a pocketd that isn't running, under its lock.
func withCloudStore(home string, f func(*cloud.Store, string) error) error {
	held, err := lock.Acquire(home)
	if err != nil {
		return err
	}
	defer held.Close()
	db, err := statedb.Open(home)
	if err != nil {
		return err
	}
	defer db.Close()
	hostID, err := state.HostID(db)
	if err != nil {
		return err
	}
	return f(cloud.NewStore(db), hostID)
}

// loginCmd signs this machine in to Zoes Cloud. Ctrl-C and an expired code end it with an error and sign nothing in.
func loginCmd(sock, home string, args []string, out io.Writer) error {
	api, force := "", false
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--force":
			force = true
		case args[i] == "--api" && i+1 < len(args):
			i++
			api = args[i]
		default:
			return errors.New(usage)
		}
	}
	if api == "" {
		api = cloudAPI()
	}
	if err := cloud.ValidBase(api); err != nil {
		return fmt.Errorf("--api: %w", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if c, err := dial(sock); err == nil {
		c.Close()
		return login(ctx, viaDaemon{sock}, api, force, out, loginTick)
	}
	return withCloudStore(home, func(store *cloud.Store, hostID string) error {
		hostname, _ := os.Hostname()
		name := computerName(hostname)
		svc := &cloud.Service{Store: store, HTTP: &http.Client{Timeout: 20 * time.Second}, Clock: loginClock, API: api, Name: func() string { return name }, Ctx: ctx}
		if err := login(ctx, inProcess{svc}, api, force, out, loginTick); err != nil {
			return err
		}
		row, err := store.Get()
		if err != nil || !row.SignedIn() {
			return err
		}
		r := &cloud.Reporter{Store: store, HostID: hostID, Name: func() string { return name }, Addrs: reach.SystemReportAddrs}
		switch err := r.Report(context.Background(), row, reach.SystemReportAddrs()); {
		case errors.Is(err, cloud.ErrForbidden):
			fmt.Fprintln(out, "Signed in, but another device of your account owns this machine, so it isn't reported. Sign that device out first.")
		case err != nil:
			fmt.Fprintf(out, "Signed in, but reporting this machine failed (%v). pocketd retries once it runs.\n", err)
		default:
			fmt.Fprintln(out, "Reported this machine to Zoes Cloud.")
		}
		return nil
	})
}

// login starts the flow on side, prints the link and the code, and waits for the approval, checking each tick.
func login(ctx context.Context, side loginSide, api string, force bool, out io.Writer, tick time.Duration) error {
	before, err := side.Status()
	if err != nil {
		return err
	}
	if before.SignedIn && !force {
		fmt.Fprintf(out, "Already signed in to %s as device %s. Use --force to sign in again.\n", before.API, before.DeviceID)
		return nil
	}
	st, err := side.Login(api, force)
	if err != nil {
		return err
	}
	if st.Pending == nil {
		return errors.New("the api gave no code")
	}
	p := st.Pending
	if p.VerificationURIComplete != "" {
		fmt.Fprintf(out, "To sign in, open\n\n  %s\n\nIf it asks for a code, enter %s.\n", p.VerificationURIComplete, p.UserCode)
	} else {
		fmt.Fprintf(out, "To sign in, open\n\n  %s\n\nand enter the code %s\n", p.VerificationURI, p.UserCode)
	}
	fmt.Fprintln(out, "\nWaiting for you to approve it (Ctrl-C to cancel)...")
	for {
		select {
		case <-ctx.Done():
			side.Cancel()
			return errors.New("login cancelled; nothing was signed in")
		case <-time.After(tick):
		}
		now, err := side.Status()
		if err != nil {
			return err
		}
		if now.Pending != nil {
			continue
		}
		if now.Error != "" {
			return errors.New(now.Error)
		}
		if now.SignedIn {
			fmt.Fprintf(out, "Signed in to %s as device %s.\n", now.API, now.DeviceID)
			return nil
		}
		return errors.New("login ended without signing in")
	}
}

// logoutCmd forgets the cloud sign-in on this machine. The machine key stays: it lives beside the host id, which
// stays too, so a later login is the same machine.
func logoutCmd(sock, home string, args []string, out io.Writer) error {
	if len(args) != 0 {
		return errors.New(usage)
	}
	if c, err := dial(sock); err == nil {
		c.Close()
		if _, err := (viaDaemon{sock}).call(ops.Msg{Op: "cloud.logout"}); err != nil {
			return err
		}
	} else if err := withCloudStore(home, func(store *cloud.Store, _ string) error {
		return (&cloud.Service{Store: store, HTTP: &http.Client{Timeout: 20 * time.Second}}).Logout(context.Background())
	}); err != nil {
		return err
	}
	fmt.Fprintln(out, "Signed out of Zoes Cloud on this machine, and its device removed from your account when the api could be reached. Its key is kept.")
	return nil
}
