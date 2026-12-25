package daemon

import (
	"log"
	"maps"
	"slices"

	"pocketd/internal/claude"
	"pocketd/internal/handoff"
	"pocketd/internal/holder"
	"pocketd/internal/proc"
	"pocketd/internal/providers"
	"pocketd/internal/state"
	"pocketd/internal/terminal"
)

// Carry holds every transcript tail still and describes each Terminal, with
// its Agent, for the pocketd that comes next: after an upgrade's exec, or after
// this one stops while holders keep the Terminals running. Release lets the
// tails go on when this pocketd does.
func (d *Daemon) Carry() []handoff.Terminal {
	d.holdTails()
	saved := map[string]state.Terminal{}
	for _, e := range d.Snapshot().Terminals {
		saved[e.TerminalID] = e
	}
	out := []handoff.Terminal{}
	for _, t := range d.Terminals.All() {
		info := t.Info()
		e, ok := saved[info.ID]
		if !ok {
			e = state.Terminal{TerminalID: info.ID, LaunchDir: info.Cwd, Cols: info.Cols, Rows: info.Rows, Local: info.Local}
		}
		pr := d.presentIn(info.ID)
		// A restart still settling saves the launch from before it, not the one its agent resumed on.
		if pr != nil && e.Launch != nil {
			pr.mu.Lock()
			l := pr.launch
			pr.mu.Unlock()
			e.Launch = &l
		}
		a := d.carried(e.AgentID, pr)
		if a != nil && pr == nil {
			d.mu.Lock()
			h := d.restoring[info.ID]
			a.LaunchUnchecked = h == nil || !h.carried
			if h != nil && !h.over && h.a.ID() == e.AgentID {
				a.RemotePID, a.RemoteURL = h.remotePID, h.remoteURL
			}
			d.mu.Unlock()
		}
		out = append(out, handoff.Terminal{Saved: e, Cmd: info.Cmd, Args: info.Args, Cwd: info.Cwd, Agent: a})
	}
	return out
}

func (d *Daemon) Release() {
	for _, pr := range d.held {
		pr.tailing.Unlock()
	}
	d.held = nil
}

// holdTails stops each transcript tail between two lines, so the next pocketd reads on from where this one
// stopped.
func (d *Daemon) holdTails() {
	for _, pr := range d.presences() {
		pr.tailing.Lock()
		d.held = append(d.held, pr)
	}
}

func (d *Daemon) presences() []*presence {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Collect(maps.Values(d.present))
}

// carried is what agentID's Agent, present as pr, keeps across the exec beyond its saved entry.
func (d *Daemon) carried(agentID string, pr *presence) *handoff.Agent {
	if agentID == "" {
		return nil
	}
	a, err := d.Agents.Get(agentID)
	if err != nil {
		return nil
	}
	s := a.Summary()
	phase := "idle"
	if turn := a.Turn(); turn == "working" || turn == "needsYou" {
		phase = turn
	}
	c := &handoff.Agent{Named: a.Named(), Phase: phase, Epoch: s.Epoch, Seq: s.MaxSeq, Background: a.Timeline.Background()}
	if pr != nil {
		c.Read = pr.tailed.Load()
		if pr.a == a && s.RemoteURL != "" {
			c.RemotePID, c.RemoteURL = pr.pid, s.RemoteURL
		}
	}
	return c
}

// Adopt takes over the pty fds a pocketd from before holders handed down
// across exec. Unlike Restore, nothing is spawned, so the login env is read in
// the background.
func (d *Daemon) Adopt(f handoff.File) {
	if d.Capture != nil {
		go d.Recapture()
	}
	for _, e := range f.Terminals {
		if e.FD == 0 {
			continue
		}
		t, err := d.Terminals.Adopt(terminal.Adopted{ID: e.Saved.TerminalID, Cmd: e.Cmd, Args: e.Args, Cwd: e.Cwd,
			Cols: e.Saved.Cols, Rows: e.Saved.Rows, FD: e.FD, Pid: e.Pid, Screen: e.Screen, Local: e.Saved.Local})
		if err != nil {
			log.Printf("adopt %s: %v", e.Saved.TerminalID, err)
			continue
		}
		if e.Agent != nil && e.Saved.AgentID != "" {
			d.expect(e.Saved, t, "", e.Agent)
		}
	}
}

// Reattach takes over the Terminals whose holders outlived the pocketd before
// this one, each under its id with its Agent. carried is what that pocketd
// handed down when it stopped cleanly; without it, an Agent goes on from its
// saved entry and its store, or from the store alone when that entry was lost.
// It returns the saved entries no running holder kept, for Restore.
func (d *Daemon) Reattach(clients []*holder.Client, carried []handoff.Terminal, saved []state.Terminal) []state.Terminal {
	if len(clients) > 0 && d.Capture != nil {
		go d.Recapture()
	}
	handed := map[string]handoff.Terminal{}
	for _, e := range carried {
		handed[e.Saved.TerminalID] = e
	}
	entries := map[string]state.Terminal{}
	for _, e := range saved {
		entries[e.TerminalID] = e
	}
	held := map[string]bool{}
	for _, c := range clients {
		if c.Exited {
			c.Close()
			continue
		}
		held[c.ID] = true
		t, err := d.Terminals.Reattach(c)
		if err != nil {
			log.Printf("reattach %s: %v", c.ID, err)
			c.Close()
			continue
		}
		e, ok := entries[c.ID]
		var agent *handoff.Agent
		if h, found := handed[c.ID]; found {
			e, ok, agent = h.Saved, true, h.Agent
		}
		if !ok || e.AgentID == "" {
			if e, ok = d.lostEntry(t); !ok {
				continue
			}
		}
		if agent == nil {
			agent = &handoff.Agent{Phase: phaseOf(e.Status), LaunchUnchecked: true}
		}
		d.expect(e, t, "", agent)
	}
	var rest []state.Terminal
	for _, e := range saved {
		if !held[e.TerminalID] {
			rest = append(rest, e)
		}
	}
	return rest
}

// lostEntry is the entry of the agent running in t, made again from its session.
func (d *Daemon) lostEntry(t *terminal.Terminal) (state.Terminal, bool) {
	_, procs, _ := foreground(t)
	provider, p, ok := agentProc(procs)
	if !ok || d.LastIn == nil {
		return state.Terminal{}, false
	}
	started, err := proc.Started(p.Pid)
	if err != nil {
		return state.Terminal{}, false
	}
	info := t.Info()
	e, ok := d.LastIn(info.ID, provider, started)
	if !ok {
		return state.Terminal{}, false
	}
	e.Cols, e.Rows, e.Local = info.Cols, info.Rows, info.Local
	// An agent Pocket launched shares the group of the Terminal's own process. Once it exits a login shell takes over,
	// which gives an agent typed there a group of its own.
	_, byPocket := launched(provider, info.Args)
	pgid, _ := t.Pgrp()
	e.Typed = !e.Chat && (!byPocket || pgid != t.Pid())
	env := proc.WithEnv(p).Env
	if d.Accounts != nil {
		e.Account = d.Accounts.Of(provider, env)
	}
	if provider == providers.Claude.ID {
		e.TranscriptPath = claude.FindTranscript(e.ConversationID, env)
	}
	return e, true
}

// phaseOf is the turn phase a saved status stands for.
func phaseOf(status string) string {
	if status == "working" || status == "needsYou" {
		return status
	}
	return "idle"
}

// handedOver settles a hint the pocketd before exec handed down. Its agent
// never stopped, so it stays attached and gets no restore notice.
func (d *Daemon) handedOver(pr *presence, h *hint) {
	pr.mu.Lock()
	pr.hooked = true
	pr.mu.Unlock()
	d.finish(h, "")
}
