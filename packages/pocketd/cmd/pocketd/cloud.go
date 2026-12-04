package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"syscall"
	"time"

	"pocketd/internal/cloud"
	"pocketd/internal/config"
	"pocketd/internal/lock"
	"pocketd/internal/ops"
	"pocketd/internal/proto"
	"pocketd/internal/reach"
	"pocketd/internal/state"
	"pocketd/internal/statedb"
)

var (
	loginTick  = time.Second
	loginClock cloud.Clock
)

var errLoginCancelled = errors.New("login cancelled; nothing was signed in")

func cloudAPI() string {
	if api := os.Getenv("ZOES_API"); api != "" {
		return api
	}
	return config.CloudAPI()
}

func systemAddrs() []netip.Addr {
	var out []netip.Addr
	for _, s := range reach.SystemReportAddrs() {
		if a, err := netip.ParseAddr(s); err == nil {
			out = append(out, a)
		}
	}
	return out
}

func opsCloud(st cloud.Status) *ops.Cloud {
	out := &ops.Cloud{SignedIn: st.SignedIn, API: st.API, DeviceID: st.DeviceID, DeviceName: st.DeviceName, Error: st.Error, Expired: st.Expired}
	if st.Pending != nil {
		p := proto.CloudPendingOf(*st.Pending)
		out.Pending = &p
	}
	return out
}

// loginReply is the status with the code Login returned: by now the approval may have cleared the status's own.
func loginReply(st cloud.Status, p cloud.Pending) *ops.Cloud {
	out := opsCloud(st)
	pending := proto.CloudPendingOf(p)
	out.Pending = &pending
	return out
}

// statusCloud is the cloud line of ops:status, which any process in a Terminal may read: never a pending code.
func statusCloud(st cloud.Status) *ops.Cloud {
	if !st.SignedIn && st.DeviceID == "" {
		return nil
	}
	return &ops.Cloud{SignedIn: st.SignedIn, API: st.API, DeviceID: st.DeviceID}
}

func cloudOps(svc *cloud.Service) func(m ops.Msg) func(ctx context.Context) ops.Msg {
	return func(m ops.Msg) func(ctx context.Context) ops.Msg {
		ticket := svc.Ticket()
		var logout func(context.Context) error
		switch m.Op {
		case "cloud.cancel":
			svc.Cancel()
		case "cloud.logout":
			logout = svc.StartLogout()
		}
		return func(ctx context.Context) ops.Msg {
			return cloudOp(ctx, svc, m, ticket, logout)
		}
	}
}

func cloudOp(ctx context.Context, svc *cloud.Service, m ops.Msg, ticket int, logout func(context.Context) error) ops.Msg {
	var err error
	var started *cloud.Pending
	switch m.Op {
	case "cloud.login":
		var p cloud.Pending
		if p, err = svc.LoginAfter(ctx, ticket, m.API, m.Force); err == nil {
			started = &p
		}
	case "cloud.logout":
		err = logout(ctx)
	}
	st, serr := svc.Status()
	if err == nil {
		err = serr
	}
	if err != nil {
		return ops.Msg{Ev: "error", ID: m.ID, Error: err.Error()}
	}
	if started != nil {
		return ops.Msg{Ev: "cloud", ID: m.ID, Cloud: loginReply(st, *started)}
	}
	return ops.Msg{Ev: "cloud", ID: m.ID, Cloud: opsCloud(st)}
}

// loginSide is where a login runs: the daemon that owns pocketd.db when one is up, else this process, holding the
// lock so the database keeps one writer.
type loginSide interface {
	Status() (*ops.Cloud, error)
	Login(ctx context.Context, api string, force bool) (*ops.Cloud, error)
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

// Login stops waiting for the daemon on ctx, which is Ctrl-C: the daemon's request to the api can be slow. Closing
// the conn ends a login whose code hasn't come back, even when the cancel reaches the daemon before the login does.
func (d viaDaemon) Login(ctx context.Context, api string, force bool) (*ops.Cloud, error) {
	c, err := dial(d.sock)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	if err := c.Send(ops.Msg{Op: "cloud.login", API: api, Force: force}); err != nil {
		return nil, err
	}
	m, err := c.Recv()
	if ctx.Err() != nil {
		d.Cancel()
		return nil, errLoginCancelled
	}
	if err == nil && m.Ev == "error" {
		err = errors.New(m.Error)
	}
	if err != nil {
		return nil, err
	}
	return m.Cloud, nil
}
func (d viaDaemon) Cancel() { d.call(ops.Msg{Op: "cloud.cancel"}) }

type inProcess struct{ svc *cloud.Service }

func (p inProcess) Status() (*ops.Cloud, error) {
	st, err := p.svc.Status()
	return opsCloud(st), err
}

func (p inProcess) Login(ctx context.Context, api string, force bool) (*ops.Cloud, error) {
	started, err := p.svc.Login(ctx, api, force)
	if err != nil {
		return nil, err
	}
	st, err := p.svc.Status()
	return loginReply(st, started), err
}

func (p inProcess) Cancel() { p.svc.Cancel() }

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

func loginCmd(sock, home string, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	apiFlag := fs.String("api", "", "api URL")
	force := fs.Bool("force", false, "sign in again over a live sign-in")
	if fs.Parse(args) != nil || fs.NArg() > 0 {
		return errors.New(usage)
	}
	api := *apiFlag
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
		return login(ctx, viaDaemon{sock}, api, *force, out, loginTick)
	}
	return withCloudStore(home, func(store *cloud.Store, hostID string) error {
		hostname, _ := os.Hostname()
		name := computerName(hostname)
		svc := &cloud.Service{Store: store, HTTP: &http.Client{Timeout: 20 * time.Second}, Clock: loginClock, API: api, Name: func() string { return name }, Ctx: ctx}
		if err := login(ctx, inProcess{svc}, api, *force, out, loginTick); err != nil {
			return err
		}
		row, err := store.Get()
		if err != nil || !row.SignedIn() {
			return err
		}
		r := &cloud.Reporter{Store: store, HostID: hostID, Name: func() string { return name }, Addrs: func() []string { return nil }, OS: cloud.SystemOS}
		switch err := r.Report(ctx, row, nil); {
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

func login(ctx context.Context, side loginSide, api string, force bool, out io.Writer, tick time.Duration) error {
	before, err := side.Status()
	if err != nil {
		return err
	}
	if before.SignedIn && !force {
		fmt.Fprintf(out, "Already signed in to %s as device %s. Use --force to sign in again.\n", before.API, deviceLabel(before))
		return nil
	}
	st, err := side.Login(ctx, api, force)
	if err != nil {
		if ctx.Err() != nil {
			return errLoginCancelled
		}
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
			return errLoginCancelled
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
		if now.Expired {
			return cloud.ErrCodeExpired
		}
		if now.SignedIn {
			fmt.Fprintf(out, "Signed in to %s as device %s.\n", now.API, deviceLabel(now))
			return nil
		}
		return errors.New("login ended without signing in")
	}
}

// deviceLabel is the device's name, or its id when the status has no name.
func deviceLabel(c *ops.Cloud) string {
	if c.DeviceName != "" {
		return c.DeviceName
	}
	return c.DeviceID
}

// logoutCmd keeps the machine key and host id, so a later login is the same machine.
func logoutCmd(sock, home string, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("logout", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	if fs.Parse(args) != nil || fs.NArg() > 0 {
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
