// Package idlestop stops the Boat machine pocketd runs on once nothing has run or been typed for a while, so the
// user pays only while it works.
package idlestop

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Config is boat.json in pocketd's home, which the desktop's pocketd leaves when it sets the machine up.
type Config struct {
	Sandbox     string `json:"sandbox"`
	IdleMinutes int    `json:"idleMinutes"`
}

// Load reads home's boat.json; false on a machine that isn't a Boat one.
func Load(home string) (Config, bool) {
	raw, err := os.ReadFile(filepath.Join(home, "boat.json"))
	if err != nil {
		return Config{}, false
	}
	var c Config
	if json.Unmarshal(raw, &c) != nil || c.Sandbox == "" || c.IdleMinutes < 1 {
		log.Printf("idlestop: boat.json is unreadable; the machine won't stop by itself")
		return Config{}, false
	}
	return c, true
}

type Watchdog struct {
	// Busy is true while an agent works or waits on the user.
	Busy  func() bool
	Idle  time.Duration
	Every time.Duration
	// Stop asks Boat to stop this machine.
	Stop func(context.Context) error
	Now  func() time.Time

	mu   sync.Mutex
	last time.Time
}

// Used counts as activity: someone typed into a terminal here.
func (w *Watchdog) Used() {
	w.mu.Lock()
	w.last = w.Now()
	w.mu.Unlock()
}

// Run watches until ctx ends, through stops too: a machine Boat resumes may still be running this process.
func (w *Watchdog) Run(ctx context.Context) {
	w.Used()
	tick := time.NewTicker(w.Every)
	defer tick.Stop()
	ticked := w.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		now := w.Now()
		// A gap longer than the idle spell is time spent stopped, which the spell mustn't count.
		resumed := now.Sub(ticked) > w.Idle
		ticked = now
		if resumed || w.Busy() {
			w.Used()
			continue
		}
		w.mu.Lock()
		quiet := w.Now().Sub(w.last)
		w.mu.Unlock()
		if quiet < w.Idle {
			continue
		}
		if err := w.Stop(ctx); err != nil {
			// Tried again after another idle spell, not every tick.
			log.Printf("idlestop: %v", err)
			w.Used()
			continue
		}
		log.Printf("idlestop: idle %s, stopped the machine", quiet.Round(time.Second))
		w.Used()
	}
}
