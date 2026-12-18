package sim

import (
	"context"
	"net/http"
	"time"

	"github.com/coder/websocket"
)

// feed sends the page what now gives, and again when it has changed: it looks each time its channel closes, and each time every
// passes. It is a socket and not
// server-sent events: a browser opens only six of those to one host, and a page with three devices needs more.
func feed[T any](w http.ResponseWriter, r *http.Request, every time.Duration, now func() (T, <-chan struct{})) {
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ctx := ws.CloseRead(r.Context())
	tick := time.NewTicker(every)
	defer tick.Stop()
	last := ""
	for {
		v, news := now()
		if body := encode(v); body != last {
			last = body
			if !tell(ctx, ws, v) {
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-news:
		case <-tick.C:
		}
	}
}

func tell(ctx context.Context, ws *websocket.Conn, v any) bool {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return ws.Write(ctx, websocket.MessageText, []byte(encode(v))) == nil
}
