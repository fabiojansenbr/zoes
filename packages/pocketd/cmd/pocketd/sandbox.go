package main

import (
	"cmp"
	"context"
	"errors"
	"os"
	"sync/atomic"
	"time"

	"pocketd/internal/hosts"
	"pocketd/internal/instabox"
	sessionmove "pocketd/internal/move"
	"pocketd/internal/ops"
	"pocketd/internal/proto"
	"pocketd/internal/sandbox"
	"pocketd/internal/sysstat"
)

// githubAPI is GitHub's API, or ZOES_GITHUB_API's, which tests point at a fake.
func githubAPI() string { return cmp.Or(os.Getenv("ZOES_GITHUB_API"), sandbox.GitHubAPI) }

// instaboxAPI is Instabox's API, or ZOES_INSTABOX_API's, which tests point at a fake.
func instaboxAPI() string { return cmp.Or(os.Getenv("ZOES_INSTABOX_API"), instabox.DefaultBase) }

// machines is this machine and its hosts, as sandboxes use them.
type machines struct {
	*hosts.Manager
	rt moveRuntime
}

func (m machines) Host(ctx context.Context, id string) (*sessionmove.Host, error) {
	return m.rt.Host(ctx, id)
}

func (m machines) Projects(ctx context.Context, id string) ([]string, error) {
	return m.rt.Projects(ctx, id)
}

func (m machines) Open(ctx context.Context, id, key string, spec proto.LaunchSpec) (string, error) {
	return m.rt.Open(ctx, id, key, spec)
}

func (m machines) Close(ctx context.Context, agent string) error { return m.rt.Close(ctx, agent) }

func (m machines) Folder(ctx context.Context, agent string) (string, error) {
	s, ok := m.Heard(ctx, agent)
	if !ok {
		return "", errors.New("That session isn't running")
	}
	return s.Cwd, nil
}

func (m machines) Stats(ctx context.Context, id string) (sysstat.Stats, error) {
	r, err := m.Operation(ctx, id, ops.Msg{Op: "stats"})
	if err == nil && r.Stats == nil {
		err = errors.New("no stats")
	}
	if err != nil {
		return sysstat.Stats{}, err
	}
	return *r.Stats, nil
}

func (m machines) Sent(id string) ([]string, error) { return m.rt.o.store.WorkingOn(id) }

// idleMeter keeps wall time: a paused sandbox's monotonic clock may stop.
type idleMeter struct{ last atomic.Int64 }

func (m *idleMeter) used() { m.last.Store(time.Now().UnixMilli()) }

// idle is the time since the last use, or since started when there was none.
func (m *idleMeter) idle(started time.Time) time.Duration {
	last := max(m.last.Load(), started.UnixMilli())
	return max(0, time.Duration(time.Now().UnixMilli()-last)*time.Millisecond)
}
