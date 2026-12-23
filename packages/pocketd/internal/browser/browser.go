// Package browser routes an MCP request to the app that owns the tab: the
// local desktop, or a paired phone. Requests never go through the shared event
// stream or the transcript store.
package browser

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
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

// Desktop is an app that shows the agent's tab: the local desktop, or a paired phone.
type Desktop struct {
	Send func(context.Context, Request) error
	Done <-chan struct{}
	// Phone is a paired phone. Its page is on the phone, so a screenshot comes back as an image to save here, and it
	// takes a chat's browser only when that chat was last sent to from the phone or no desktop is connected.
	Phone bool
}

// Unavailable is the answer when no app can show the tab.
const Unavailable = "Open this chat in Zoes, on this computer's desktop app or on a paired iPhone, to use the browser"

// Cancel names the request that stops the one sharing its ID. It has no answer of its own.
const Cancel = "browser_cancel"

// The desktop went with the request in hand, so nobody knows how far it got.
const gone = "The browser desktop disconnected before confirming this, so it may still have taken effect"

type pending struct {
	desktop *Desktop
	agent   string
	reply   chan Result
	// The caller has gone, but the desktop may still be acting on the page.
	// Its chat stays busy until the desktop says that work has ended.
	abandoned bool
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
	// The app each chat was last sent a message from, where its next tab opens.
	recent map[string]*Desktop
}

// Touch says the user sent agent a message from d, so the agent's next tab opens there.
func (b *Bridge) Touch(agent string, d *Desktop) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !slices.Contains(b.desktops, d) {
		return
	}
	if b.recent == nil {
		b.recent = make(map[string]*Desktop)
	}
	b.recent[agent] = d
}

// pick is where a chat with no tab opens one: the app it was last sent a message from, else the newest desktop, else
// the newest phone. Called with b.mu held and at least one app connected.
func (b *Bridge) pick(agent string) *Desktop {
	if d := b.recent[agent]; d != nil {
		return d
	}
	for _, d := range slices.Backward(b.desktops) {
		if !d.Phone {
			return d
		}
	}
	return b.desktops[len(b.desktops)-1]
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
		for agent, recent := range b.recent {
			if recent == d {
				delete(b.recent, agent)
			}
		}
		for ref, a := range b.approvals {
			if a.desktop == d {
				delete(b.approvals, ref)
			}
		}
		for id, p := range b.waiting {
			if p.desktop == d {
				b.settle(id, p, Result{Error: gone})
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
		b.settle(id, p, result)
	}
}

// settle ends a request with b.mu held.
func (b *Bridge) settle(id string, p pending, result Result) {
	delete(b.waiting, id)
	if p.abandoned {
		delete(b.busy, p.agent)
	}
	p.reply <- result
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
		return nil, errors.New(Unavailable)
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
		d = b.pick(agent)
		// Navigation may time out with a usable tab still on this desktop.
		if tool == "browser_open" {
			b.owners[agent] = d
		}
	}
	reply := make(chan Result, 1)
	b.waiting[req.ID] = pending{desktop: d, agent: agent, reply: reply}
	b.busy[agent] = true
	b.mu.Unlock()
	abandoned := false
	defer func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if p, ok := b.waiting[req.ID]; ok && abandoned {
			p.abandoned = true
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
		abandoned = true
		stop, finish := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer finish()
		_ = d.Send(stop, Request{req.Type, req.ID, agent, Cancel, json.RawMessage("{}"), time.Now().Add(time.Second).UnixMilli()})
		return nil, fmt.Errorf("The browser didn't confirm this in time, so it may still have taken effect: %w", ctx.Err())
	case <-d.Done:
		return nil, errors.New(gone)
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
		if tool == "browser_screenshot" && d.Phone {
			return savePhoneImage(result.Value)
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

// savePhoneImage writes the viewport a phone sent to a private file here, where the agent reads it, and answers its
// path as a desktop does.
func savePhoneImage(value json.RawMessage) (json.RawMessage, error) {
	var shot struct {
		Image  string `json:"image"`
		Format string `json:"format"`
	}
	if json.Unmarshal(value, &shot) != nil || shot.Image == "" || shot.Format != "png" && shot.Format != "jpeg" {
		return nil, errors.New("The phone sent no image")
	}
	data, err := base64.StdEncoding.DecodeString(shot.Image)
	if err != nil {
		return nil, errors.New("The phone sent no image")
	}
	ext := ".png"
	if shot.Format == "jpeg" {
		ext = ".jpg"
	}
	f, err := os.CreateTemp("", "zoes-browser-*"+ext)
	if err != nil {
		return nil, err
	}
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(f.Name())
		return nil, err
	}
	return json.Marshal(map[string]string{"path": f.Name()})
}
