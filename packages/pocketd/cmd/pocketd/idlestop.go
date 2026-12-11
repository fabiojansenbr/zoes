package main

import (
	"bytes"
	"context"
	"fmt"
	"time"

	"pocketd/internal/hostop"
	"pocketd/internal/idlestop"
)

// watchIdle stops this machine through Boat's CLI once it sits idle, when it is a Boat machine; it returns what to
// call on each keystroke, which counts as use, as busy does.
func watchIdle(ctx context.Context, home string, busy func() bool, env func() []string) func() {
	cfg, ok := idlestop.Load(home)
	if !ok {
		return func() {}
	}
	w := &idlestop.Watchdog{Busy: busy, Idle: time.Duration(cfg.IdleMinutes) * time.Minute, Every: 30 * time.Second, Now: time.Now,
		// Boat signs its CLI in for the sandbox in login shells, which env is.
		Stop: func(ctx context.Context) error {
			code, _, stderr, err := hostop.Run(ctx, env(), "", []string{"boat", "stop", cfg.Sandbox}, nil, time.Minute)
			if err == nil && code != 0 {
				err = fmt.Errorf("boat stop: exit %d: %s", code, bytes.TrimSpace(stderr))
			}
			return err
		}}
	go w.Run(ctx)
	return w.Used
}
