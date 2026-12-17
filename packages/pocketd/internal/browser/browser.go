// Package browser routes an MCP request to the local desktop that owns the tab.
// Requests never go through the shared event stream or the transcript store.
package browser

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"
)

type Request struct {
	Type     string          `json:"type"`
	ID       string          `json:"id"`
	AgentID  string          `json:"agentId"`
	Tool     string          `json:"tool"`
	Args     json.RawMessage `json:"args"`
	Deadline int64           `json:"deadline"`
}

type Result struct {
	Value json.RawMessage `json:"value,omitempty"`
	Error string          `json:"error,omitempty"`
}

type Desktop struct {
	Send func(context.Context, Request) error
	Done <-chan struct{}
}

type pending struct {
	desktop *Desktop
	reply   chan Result
	// After a canceled redemption, only the desktop can confirm release.
	interrupted string
}

type approval struct {
	desktop *Desktop
	agent   string
	scope   string
}

type Bridge struct {
	approvals map[string]approval
	mu        sync.Mutex
	desktops  []*Desktop
	waiting   map[string]pending
	busy      map[string]bool
	owners    map[string]*Desktop // browser_open through browser_stop, even across a second hello
}

func (b *Bridge) Connect(d *Desktop) func() {
	b.mu.Lock()
	b.desktops = append(b.desktops, d)
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		for agent, owner := range b.owners {
			if owner == d {
				delete(b.owners, agent)
			}
		}
		for ref, a := range b.approvals {
			if a.desktop == d {
				delete(b.approvals, ref)
			}
		}
		for id, p := range b.waiting {
			if p.desktop == d {
				delete(b.waiting, id)
				if p.interrupted != "" {
					delete(b.busy, p.interrupted)
				}
				p.reply <- Result{Error: "The browser desktop disconnected"}
			}
		}
		for i, current := range b.desktops {
			if current == d {
				b.desktops = append(b.desktops[:i], b.desktops[i+1:]...)
				break
			}
		}
	}
}

func (b *Bridge) Answer(d *Desktop, id string, result Result) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if p, ok := b.waiting[id]; ok && p.desktop == d {
		delete(b.waiting, id)
		if p.interrupted != "" {
			delete(b.busy, p.interrupted)
		}
		p.reply <- result
	}
}

func (b *Bridge) Call(ctx context.Context, agent, tool string, args json.RawMessage) (json.RawMessage, error) {
	timeout := 15 * time.Second
	if tool == "browser_open" || tool == "request_secret" {
		timeout = 45 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	deadline, _ := ctx.Deadline()
	req := Request{"browser.request", rand.Text(), agent, tool, args, deadline.UnixMilli()}
	b.mu.Lock()
	if len(b.desktops) == 0 {
		b.mu.Unlock()
		return nil, errors.New("Open this chat on a local Zoes desktop with browser control")
	}
	if b.busy[agent] {
		b.mu.Unlock()
		return nil, errors.New("Wait for this chat's browser request to finish")
	}
	if b.waiting == nil {
		b.waiting = make(map[string]pending)
		b.busy = make(map[string]bool)
		b.owners = make(map[string]*Desktop)
		b.approvals = make(map[string]approval)
	}
	var target struct {
		Ref   string `json:"secretRef"`
		Scope string `json:"scope"`
	}
	d := b.owners[agent]
	if tool == "use_secret" || tool == "request_secret" {
		if json.Unmarshal(args, &target) != nil {
			b.mu.Unlock()
			return nil, errors.New("Invalid private request")
		}
		if tool == "use_secret" {
			a, ok := b.approvals[target.Ref]
			if !ok || a.agent != agent || a.scope != target.Scope {
				b.mu.Unlock()
				return nil, errors.New("No matching desktop approval")
			}
			d = a.desktop
			delete(b.approvals, target.Ref)
		}
	}
	if d == nil {
		d = b.desktops[len(b.desktops)-1]
		// Navigation may time out with a usable tab still on this desktop.
		if tool == "browser_open" {
			b.owners[agent] = d
		}
	}
	reply := make(chan Result, 1)
	b.waiting[req.ID] = pending{desktop: d, reply: reply}
	b.busy[agent] = true
	b.mu.Unlock()
	var interrupted bool
	defer func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if p, ok := b.waiting[req.ID]; interrupted && ok {
			p.interrupted = agent
			b.waiting[req.ID] = p
			return
		}
		delete(b.waiting, req.ID)
		delete(b.busy, agent)
	}()
	if err := d.Send(ctx, req); err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		interrupted = tool == "use_secret"
		if tool == "request_secret" {
			// An interrupted tool must not leave an actionable card behind.
			// Address the original desktop even if another one has connected.
			stop, finish := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
			defer finish()
			_ = d.Send(stop, Request{Type: req.Type, ID: req.ID, AgentID: agent, Tool: "cancel_secret", Args: json.RawMessage("{}"), Deadline: time.Now().Add(2 * time.Second).UnixMilli()})
		}
		return nil, ctx.Err()
	case <-d.Done:
		return nil, errors.New("The browser desktop disconnected")
	case result := <-reply:
		if tool == "browser_stop" || result.Error == "Use browser_open first" {
			b.mu.Lock()
			delete(b.owners, agent)
			b.mu.Unlock()
		}
		if result.Error != "" {
			return nil, errors.New(result.Error)
		}
		if len(result.Value) == 0 {
			return nil, errors.New("Empty browser result")
		}
		if tool == "request_secret" {
			var status struct {
				OK bool `json:"ok"`
			}
			if json.Unmarshal(result.Value, &status) == nil && status.OK && target.Ref != "" {
				b.mu.Lock()
				if slices.Contains(b.desktops, d) {
					b.approvals[target.Ref] = approval{desktop: d, agent: agent, scope: target.Scope}
					time.AfterFunc(time.Minute, func() {
						b.mu.Lock()
						delete(b.approvals, target.Ref)
						b.mu.Unlock()
					})
				}
				b.mu.Unlock()
			}
		}
		return result.Value, nil
	}
}
