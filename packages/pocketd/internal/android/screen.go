package android

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/coder/websocket"

	"pocketd/internal/device"
)

// side bounds the streamed picture. The emulator fits its screen within a square of it, whichever way it is turned, so
// a phone comes 720 wide: sharp in a panel, and encoded in half a frame's time.
const side = 1600

const quality = 78

// frame is one picture of the screen, as a JPEG.
type frame struct {
	jpeg          []byte
	width, height int
	// turn is how far the device is turned from its natural way up, in quarters.
	turn int
	seq  int
}

// screen is a running emulator's picture and input. One stream from the emulator feeds every viewer, and only while
// there are any.
type screen struct {
	emulator
	sdk    sdk
	client *client

	mu      sync.Mutex
	viewers int
	stop    context.CancelFunc
	last    frame
	// news closes when last changes.
	news chan struct{}
	// down are the touches under way by finger, so one cut off with its viewer is lifted.
	size [2]int
}

func newScreen(e emulator, s sdk) *screen {
	return &screen{emulator: e, sdk: s, client: newClient(e.grpc, e.token), news: make(chan struct{})}
}

func (s *screen) close() {
	s.mu.Lock()
	if s.stop != nil {
		s.stop()
	}
	s.mu.Unlock()
	s.client.close()
}

func (s *screen) shell(ctx context.Context, limit time.Duration, command string) (string, error) {
	return s.sdk.run(ctx, limit, s.sdk.adb(), "-s", s.serial, "shell", command)
}

// watch starts the stream for its first viewer; the func it returns ends it with the last.
func (s *screen) watch() func() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.viewers++
	if s.viewers == 1 {
		ctx, cancel := context.WithCancel(context.Background())
		s.stop = cancel
		go s.feed(ctx)
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.viewers--; s.viewers == 0 {
				s.stop()
				s.stop = nil
			}
		})
	}
}

func (s *screen) feed(ctx context.Context) {
	format := msg{}.int(1, rgba8888).int(3, side).int(4, side)
	for ctx.Err() == nil {
		var buf bytes.Buffer
		_ = s.client.stream(ctx, "streamScreenshot", format, func(b []byte) error {
			p, err := parsePicture(b)
			if err != nil {
				return nil // a frame with no picture comes while the screen is off
			}
			buf.Reset()
			if err := jpeg.Encode(&buf, p.image(), &jpeg.Options{Quality: quality}); err != nil {
				return err
			}
			s.show(frame{jpeg: bytes.Clone(buf.Bytes()), width: p.width, height: p.height, turn: p.turn})
			return nil
		})
		select {
		case <-ctx.Done():
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (s *screen) show(f frame) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f.seq = s.last.seq + 1
	s.last = f
	close(s.news)
	s.news = make(chan struct{})
}

func (s *screen) now() (frame, <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last, s.news
}

const rgba8888 = 1

type picture struct {
	width, height, turn int
	rgba                []byte
}

func (p picture) image() image.Image {
	return &image.RGBA{Pix: p.rgba, Stride: 4 * p.width, Rect: image.Rect(0, 0, p.width, p.height)}
}

// parsePicture reads the emulator's Image: its format in field 1, with the turn in a message of its own, and the
// pixels in field 4.
func parsePicture(b []byte) (picture, error) {
	var p picture
	err := fields(b, func(field int, _ uint64, data []byte) {
		switch field {
		case 1:
			_ = fields(data, func(field int, n uint64, data []byte) {
				switch field {
				case 2:
					_ = fields(data, func(field int, n uint64, _ []byte) {
						if field == 1 {
							p.turn = int(n & 3)
						}
					})
				case 3:
					p.width = int(n)
				case 4:
					p.height = int(n)
				}
			})
		case 4:
			p.rgba = data
		}
	})
	if err != nil {
		return p, err
	}
	if p.width <= 0 || p.height <= 0 || len(p.rgba) != 4*p.width*p.height {
		return p, errors.New("the emulator sent no picture")
	}
	return p, nil
}

const boundary = "zoesframe"

// serveMJPEG sends each frame as it comes; a viewer that falls behind skips to the newest. The boundary follows its
// frame at once, since a browser shows a part only when it has ended, and the screen may then stay still for hours.
func (s *screen) serveMJPEG(w http.ResponseWriter, r *http.Request) {
	defer s.watch()()
	w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary="+boundary)
	w.Header().Set("Cache-Control", "no-store")
	out := http.NewResponseController(w)
	fmt.Fprintf(w, "--%s\r\n", boundary)
	seen := 0
	for {
		f, news := s.now()
		if f.seq != seen && f.jpeg != nil {
			seen = f.seq
			fmt.Fprintf(w, "Content-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n", len(f.jpeg))
			w.Write(f.jpeg)
			if _, err := fmt.Fprintf(w, "\r\n--%s\r\n", boundary); err != nil || out.Flush() != nil {
				return
			}
		}
		select {
		case <-r.Context().Done():
			return
		case <-news:
		}
	}
}

// The tags and bodies of the page's socket, which are serve-sim's.
const (
	tagTouch  = 0x03
	tagButton = 0x04
	tagKey    = 0x06
	tagTurn   = 0x07
	tagScreen = 0x82
)

func (s *screen) serveInput(w http.ResponseWriter, r *http.Request) {
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	defer s.watch()()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go func() {
		defer cancel()
		told := [3]int{}
		for {
			f, news := s.now()
			if at := [3]int{f.width, f.height, f.turn}; f.seq > 0 && at != told {
				told = at
				body := jsonBytes(map[string]any{"width": f.width, "height": f.height, "orientation": orientation(f.turn)})
				if ws.Write(ctx, websocket.MessageBinary, append([]byte{tagScreen}, body...)) != nil {
					return
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-news:
			}
		}
	}()
	held := false
	var last struct{ x, y float64 }
	defer func() {
		// A finger left down by a page that went away would hold whatever it was on.
		if held {
			up, done := context.WithTimeout(context.Background(), time.Second)
			defer done()
			_ = s.touch(up, false, device.Point{X: last.x, Y: last.y})
		}
	}()
	for {
		_, b, err := ws.Read(ctx)
		if err != nil {
			return
		}
		if len(b) < 2 {
			continue
		}
		var v struct {
			Type, Button, Orientation string
			X, Y                      float64
			Usage                     int
		}
		if json.Unmarshal(b[1:], &v) != nil {
			continue
		}
		switch b[0] {
		case tagTouch:
			down := v.Type != "end"
			last.x, last.y = v.X, v.Y
			err = s.touch(ctx, down, device.Point{X: v.X, Y: v.Y})
			// A lift the emulator never got is still owed when the page goes.
			if down || err == nil {
				held = down
			}
		case tagButton:
			err = s.press(ctx, v.Button)
		case tagKey:
			err = s.key(ctx, v.Usage, v.Type == "up")
		case tagTurn:
			go func() { _ = s.rotate(ctx, v.Orientation) }()
		}
		// One lost input is no reason to drop the socket: the emulator may be restarting.
		_ = err
	}
}

func orientation(turn int) string {
	return [...]string{"portrait", "landscape_left", "portrait_upside_down", "landscape_right"}[turn&3]
}

// natural maps a point on the picture as shown to one on the panel as it was built, which is where touches go.
func natural(x, y float64, turn int) (float64, float64) {
	switch turn & 3 {
	case 1:
		return 1 - y, x
	case 2:
		return 1 - x, 1 - y
	case 3:
		return y, 1 - x
	}
	return x, y
}

var sizePattern = regexp.MustCompile(`(\d+)x(\d+)`)

// pixels is the panel's own size, as it was built.
func (s *screen) pixels(ctx context.Context) ([2]int, error) {
	s.mu.Lock()
	size := s.size
	s.mu.Unlock()
	if size[0] > 0 {
		return size, nil
	}
	out, err := s.shell(ctx, 5*time.Second, "wm size")
	if err != nil {
		return size, err
	}
	m := sizePattern.FindStringSubmatch(out)
	if m == nil {
		return size, errors.New("Couldn't read the screen's size")
	}
	size[0], _ = strconv.Atoi(m[1])
	size[1], _ = strconv.Atoi(m[2])
	s.mu.Lock()
	s.size = size
	s.mu.Unlock()
	return size, nil
}

// touch puts a finger at each of at, or lifts them.
func (s *screen) touch(ctx context.Context, down bool, at ...device.Point) error {
	size, err := s.pixels(ctx)
	if err != nil {
		return err
	}
	f, _ := s.now()
	pressure := int64(0)
	if down {
		pressure = 1
	}
	px := func(v float64, n int) int64 { return int64(min(max(v, 0)*float64(n), float64(n-1))) }
	var event msg
	for i, p := range at {
		x, y := natural(p.X, p.Y, f.turn)
		event = event.bytes(1, msg{}.int(1, px(x, size[0])).int(2, px(y, size[1])).int(3, int64(i)).int(4, pressure))
	}
	_, err = s.client.call(ctx, "sendTouch", event)
	return err
}

// buttons are the emulator's names for the keys under the screen.
var buttons = map[string]string{"home": "GoHome", "back": "GoBack", "recents": "AppSwitch"}

const keyPress = 2

func (s *screen) press(ctx context.Context, button string) error {
	name, ok := buttons[button]
	if !ok {
		return fmt.Errorf("Android has no %s button", button)
	}
	_, err := s.client.call(ctx, "sendKey", msg{}.int(2, keyPress).string(4, name))
	return err
}

// key sends a key by its USB usage, so the page and the emulator need no layout of their own.
func (s *screen) key(ctx context.Context, usage int, up bool) error {
	if usage <= 0 || usage > 0xff {
		return nil
	}
	_, err := s.client.call(ctx, "sendKey", msg{}.int(2, map[bool]int64{true: 1}[up]).int(3, 0x070000|int64(usage)))
	return err
}

// rotate turns the device until its picture lies as asked. An app that only comes one way up leaves it as it was.
func (s *screen) rotate(ctx context.Context, to string) error {
	if _, err := s.shell(ctx, 5*time.Second, "settings put system accelerometer_rotation 1"); err != nil {
		return err
	}
	defer s.watch()()
	wide := to != "portrait"
	turn := func() error {
		_, err := s.sdk.run(ctx, 5*time.Second, s.sdk.adb(), "-s", s.serial, "emu", "rotate")
		return err
	}
	for range 3 {
		if err := turn(); err != nil {
			return err
		}
		for end := time.Now().Add(1500 * time.Millisecond); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			if f, _ := s.now(); f.seq > 0 && (f.width > f.height) == wide && (wide || f.turn == 0) {
				return nil
			}
		}
	}
	// The fourth quarter turn is the way it was.
	if err := turn(); err != nil {
		return err
	}
	return errors.New("This app doesn't turn")
}
