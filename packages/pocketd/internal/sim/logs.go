package sim

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"pocketd/internal/device"

	"github.com/coder/websocket"
)

// logBack is how far back the page's log starts, crashEvery how often the page hears of new crashes.
const logBack, crashEvery = 5 * time.Minute, 3 * time.Second

// logged is a message of the page's log. Start empties what it shows, Dropped is how many lines came too fast to send.
type logged struct {
	Start   bool          `json:"start,omitempty"`
	Lines   []device.Line `json:"lines,omitempty"`
	Dropped int           `json:"dropped,omitempty"`
	Error   string        `json:"error,omitempty"`
}

// maxBatch is the most lines in one message, five of which go a second: more than anyone reads.
const maxBatch = 400

// logs sends app's log as it is written, in batches.
func (s *Service) logs(w http.ResponseWriter, r *http.Request, d device.Driver, udid, app string) {
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ctx, cancel := context.WithCancel(ws.CloseRead(r.Context()))
	defer cancel()
	lines, ended := make(chan device.Line, 1024), make(chan error, 1)
	go func() {
		ended <- d.Logs(ctx, udid, device.LogAsk{App: app, Since: time.Now().Add(-logBack), Follow: true}, func(l device.Line) {
			select {
			case lines <- l:
			case <-ctx.Done():
			}
		})
	}()
	if !tell(ctx, ws, logged{Start: true}) {
		return
	}
	var batch []device.Line
	dropped := 0
	flush := func() bool {
		if len(batch) == 0 {
			return true
		}
		ok := tell(ctx, ws, logged{Lines: batch, Dropped: dropped})
		batch, dropped = nil, 0
		return ok
	}
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case l := <-lines:
			if len(batch) == maxBatch {
				batch = batch[1:]
				dropped++
			}
			batch = append(batch, l)
		case <-tick.C:
			if !flush() {
				return
			}
		case err := <-ended:
			for len(lines) > 0 {
				batch = append(batch, <-lines)
			}
			if flush() && ctx.Err() == nil {
				tell(ctx, ws, logged{Error: cmp.Or(err, errors.New("The device's log ended")).Error()})
				ws.Close(websocket.StatusNormalClosure, "")
			}
			return
		}
	}
}

// LogWant is which lines an agent asked for.
type LogWant struct {
	App string `json:"app,omitempty"`
	// Level is the least that counts, Contains what a line must say.
	Level    string `json:"level,omitempty"`
	Contains string `json:"contains,omitempty"`
	Minutes  int    `json:"minutes,omitempty"`
	Limit    int    `json:"limit,omitempty"`
}

// Logged is the last lines that matched, the oldest first; Earlier counts those before them.
type Logged struct {
	App     string   `json:"app,omitempty"`
	Lines   []string `json:"lines"`
	Earlier int      `json:"earlier,omitempty"`
}

// readLog is the last of a device's log, for an agent.
func readLog(ctx context.Context, d device.Driver, udid string, q LogWant) (Logged, error) {
	// What an agent sends isn't held to the tool's schema: below one is not asked for.
	limit, minutes := 100, 5
	if q.Limit > 0 {
		limit = min(500, q.Limit)
	}
	if q.Minutes > 0 {
		minutes = min(60, q.Minutes)
	}
	least := max(0, slices.Index(device.Levels, q.Level))
	out := Logged{App: q.App, Lines: []string{}}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	since := time.Now().Add(-time.Duration(minutes) * time.Minute)
	err := d.Logs(ctx, udid, device.LogAsk{App: q.App, Since: since}, func(l device.Line) {
		if slices.Index(device.Levels, l.Level) < least || !strings.Contains(strings.ToLower(l.Text+" "+l.Tag), strings.ToLower(q.Contains)) {
			return
		}
		if len(out.Lines) == limit {
			out.Lines = out.Lines[1:]
			out.Earlier++
		}
		from := l.Tag
		if q.App == "" {
			from = strings.TrimSpace(l.App + " " + l.Tag)
		}
		out.Lines = append(out.Lines, fmt.Sprintf("%s %s %s: %s", time.UnixMilli(l.At).Format("15:04:05.000"), l.Level, from, clip(l.Text)))
	})
	return out, err
}

// died is a crash since the agent last heard of one, so an act that broke the app says so. Looking for it must not hold
// up the answer it goes with.
func (s *Service) died(ctx context.Context, d device.Driver, udid string) *device.Crash {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	// A Mac writes why an app died well after it did, too late for the act that broke it.
	quit := ""
	if q, ok := d.(interface{ Quit(udid string) string }); ok {
		quit = q.Quit(udid)
	}
	all, err := d.Crashes(ctx, udid)
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.held(udid)
	if err != nil || len(all) == 0 || all[0].At <= h.heard {
		if quit == "" {
			return nil
		}
		h.heard = time.Now().UnixMilli()
		return &device.Crash{At: h.heard, App: quit, Soon: true, What: "It closed. If it crashed, device_crashes says why within a minute"}
	}
	h.heard = all[0].At
	c := all[0]
	// The stack is in device_crashes, for when it is wanted.
	c.Stack = nil
	return &c
}
