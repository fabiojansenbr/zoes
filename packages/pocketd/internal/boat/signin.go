package boat

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

// SigninWithin is how long a sign-in link works.
const SigninWithin = 15 * time.Minute

var (
	ErrDenied   = errors.New("Boat sign-in was cancelled in the browser")
	ErrTimedOut = errors.New("Boat sign-in timed out. Try again.")
	ErrRefused  = errors.New("Boat didn't let Zoes sign in. Try again.")
)

// Signin is one browser sign-in waiting on its loopback redirect.
type Signin struct {
	// URL is what the user opens in the browser.
	URL string

	srv    *http.Server
	cancel context.CancelFunc
	once   sync.Once
}

// Begin listens on a free loopback port for Boat's redirect and says where to send the browser. done runs once, with
// the tokens or why there are none, before the browser sees its page: it saves the tokens, and fails if it can't.
// Cancel ends the sign-in without calling it.
func (o OAuth) Begin(within time.Duration, done func(Tokens, error) error) (*Signin, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	redirect := fmt.Sprintf("http://localhost:%d/callback", ln.Addr().(*net.TCPAddr).Port)
	verifier, state := Random(32), Random(16)
	ctx, cancel := context.WithTimeout(context.Background(), within)
	s := &Signin{URL: o.AuthorizeURL(redirect, state, Challenge(verifier)), cancel: cancel}

	var claimed atomic.Bool
	mux := http.NewServeMux()
	mux.HandleFunc("GET /callback", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(state)) != 1 {
			page(w, http.StatusBadRequest, "This link isn't from Zoes. Go back to Zoes and try again.")
			return
		}
		if !claimed.CompareAndSwap(false, true) {
			page(w, http.StatusConflict, "Already signed in. You can go back to Zoes.")
			return
		}
		var tokens Tokens
		var err error
		switch code := q.Get("code"); {
		case q.Get("error") != "":
			err = ErrDenied
		case code == "":
			err = ErrRefused
		default:
			if tokens, err = o.Exchange(ctx, code, redirect, verifier); err != nil {
				err = ErrRefused
			}
		}
		ran := false
		s.once.Do(func() {
			ran = true
			if err = done(tokens, err); err != nil {
				page(w, http.StatusBadGateway, "Zoes couldn't finish signing in. Go back to Zoes and try again.")
				return
			}
			page(w, http.StatusOK, "You're signed in. You can go back to Zoes.")
		})
		if !ran {
			page(w, http.StatusGone, "This sign-in has ended. Go back to Zoes.")
		}
		go s.close()
	})
	s.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go s.srv.Serve(ln)
	go func() {
		<-ctx.Done()
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			s.once.Do(func() { done(Tokens{}, ErrTimedOut) })
		}
		s.close()
	}()
	return s, nil
}

// Cancel ends the sign-in; the link stops working.
func (s *Signin) Cancel() {
	s.once.Do(func() {})
	s.close()
}

func (s *Signin) close() {
	s.cancel()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s.srv.Shutdown(ctx)
}

func page(w http.ResponseWriter, status int, text string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	// The address holds the authorization code.
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(status)
	fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><title>Zoes</title><body style="font:16px system-ui;display:grid;place-items:center;height:100vh;margin:0"><p>%s</p>`, html.EscapeString(text))
}
