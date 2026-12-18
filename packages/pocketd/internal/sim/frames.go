package sim

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/textproto"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// A device on another machine is watched over whatever link there is to it, often far thinner than its picture: an
// iPhone's MJPEG alone can be 5 MB/s. Sent as it comes, it queues in the link and shows later and later. So frames
// carries it, there and wherever the page can't decode H.264: the newest picture only, never more than a few on their way, sized to what gets through.

// inFlight is how many pictures may be on their way unseen. Fewer waste a distant link; more only add delay.
const inFlight = 6

// settled is how long a screen is still before it is sent once more, sharp.
const settled = 350 * time.Millisecond

// level is how a picture is sent: its shorter side in pixels, and its JPEG quality.
type level struct{ side, quality int }

var levels = []level{{300, 40}, {360, 45}, {420, 50}, {500, 55}, {600, 62}, {720, 70}}

var sharp = level{1080, 80}

// pace picks the level for a link from what the viewer says has arrived.
type pace struct {
	at int
	// sent is the pictures on their way, the oldest first.
	sent []sent
	// best is the quickest a picture got there and was answered for: the link with nothing queued in it.
	best  time.Duration
	quick int
}

type sent struct {
	at time.Time
	// big is one made big on purpose. unfair is that, or one that left behind it or behind others as late as it: how
	// long it takes says nothing of the rest.
	big, unfair bool
}

func newPace() *pace { return &pace{at: 2} }

func (p *pace) level() level { return levels[p.at] }
func (p *pace) full() bool   { return len(p.sent) >= inFlight }

func (p *pace) left(at time.Time, big bool) {
	// Only a big one holds back what leaves after it. One that is unfair for having been held back holds back nothing,
	// or a screen that keeps moving would never be measured again.
	p.sent = append(p.sent, sent{at, big, big || slices.ContainsFunc(p.sent, func(s sent) bool { return s.big })})
}

// arrived takes the viewer's answer for the oldest picture on its way. One that took long beside the link's best was
// waiting behind others: the pictures are too big for it. A run of quick ones earns bigger ones.
func (p *pace) arrived(now time.Time) {
	if len(p.sent) == 0 {
		return
	}
	first := p.sent[0]
	p.sent = p.sent[1:]
	if first.unfair {
		return
	}
	took := now.Sub(first.at)
	if p.best == 0 || took < p.best {
		p.best = took
	}
	switch {
	case took < 40*time.Millisecond:
		// As on this machine or beside it: there is no link to spare.
		p.at = len(levels) - 1
	case took > p.best+120*time.Millisecond:
		// Those already behind it were sized as it was, and will be as late.
		for i := range p.sent {
			p.sent[i].unfair = true
		}
		p.quick = 0
		p.at = max(0, p.at-1)
	case took < p.best+50*time.Millisecond:
		if p.quick++; p.quick >= 30 {
			p.quick = 0
			p.at = min(len(levels)-1, p.at+1)
		}
	default:
		p.quick = 0
	}
}

// latest keeps the newest picture of a stream, for a viewer slower than it.
type latest struct {
	mu   sync.Mutex
	jpeg []byte
	seq  int
	news chan struct{}
}

func (l *latest) put(b []byte) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if bytes.Equal(b, l.jpeg) {
		return
	}
	l.jpeg = b
	l.seq++
	close(l.news)
	l.news = make(chan struct{})
}

func (l *latest) get() ([]byte, int, <-chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.jpeg, l.seq, l.news
}

// frames sends udid's screen over a socket, a JPEG a message. The viewer answers each with any message.
func (s *Service) frames(w http.ResponseWriter, r *http.Request, d streamer, udid string) {
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	l := &latest{news: make(chan struct{})}
	go func() {
		defer cancel()
		_ = watchJPEG(ctx, d, udid, l.put)
	}()
	acks := make(chan struct{}, inFlight)
	go func() {
		defer cancel()
		for {
			if _, _, err := ws.Read(ctx); err != nil {
				return
			}
			select {
			case acks <- struct{}{}:
			case <-ctx.Done():
				return
			}
		}
	}()

	p := newPace()
	send := func(b []byte, v level) bool {
		out, err := shrink(b, v)
		if err != nil {
			return true // a picture cut short; the next is whole
		}
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		p.left(time.Now(), v == sharp)
		return ws.Write(ctx, websocket.MessageBinary, out) == nil
	}
	seen, crisp := 0, true
	still := time.NewTimer(time.Hour)
	for {
		b, seq, news := l.get()
		if seq != seen && !p.full() {
			seen, crisp = seq, false
			if !send(b, p.level()) {
				return
			}
			still.Reset(settled)
			continue
		}
		if p.full() {
			news = nil
		}
		select {
		case <-ctx.Done():
			return
		case <-acks:
			p.arrived(time.Now())
		case <-news:
		case <-still.C:
			switch {
			case crisp || seq != seen:
			case len(p.sent) > 0:
				still.Reset(settled)
			default:
				crisp = true
				if !send(b, sharp) {
					return
				}
			}
		}
	}
}

// streamer is the part of a driver frames needs.
type streamer interface {
	Serve(w http.ResponseWriter, r *http.Request, udid, what string)
}

// watchJPEG gives on each picture of udid's MJPEG until ctx ends or the stream does.
func watchJPEG(ctx context.Context, d streamer, udid string, on func([]byte)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://devices/", nil)
	if err != nil {
		return err
	}
	pr, pw := io.Pipe()
	stop := context.AfterFunc(ctx, func() { pr.CloseWithError(ctx.Err()) })
	defer stop()
	defer pr.Close()
	go func() {
		// A reverse proxy whose viewer left panics with ErrAbortHandler, for the server it thinks it is under.
		defer func() { _ = recover(); pw.Close() }()
		d.Serve(&pipeWriter{w: pw, header: http.Header{}}, r, udid, "stream.mjpeg")
	}()
	return readMJPEG(pr, on)
}

// pipeWriter is the response of a stream that is read here.
type pipeWriter struct {
	w      io.Writer
	header http.Header
}

func (p *pipeWriter) Header() http.Header         { return p.header }
func (p *pipeWriter) WriteHeader(int)             {}
func (p *pipeWriter) Write(b []byte) (int, error) { return p.w.Write(b) }
func (p *pipeWriter) Flush()                      {}

const maxFrame = 16 << 20

// readMJPEG reads each part by its length, not up to the next boundary, which may come only with the next picture.
func readMJPEG(r io.Reader, on func([]byte)) error {
	br := bufio.NewReaderSize(r, 64<<10)
	tp := textproto.NewReader(br)
	for {
		line, err := tp.ReadLine()
		if err != nil {
			return err
		}
		if len(line) < 2 || line[:2] != "--" {
			continue
		}
		head, err := tp.ReadMIMEHeader()
		if err != nil {
			return err
		}
		n, err := strconv.Atoi(head.Get("Content-Length"))
		if err != nil || n <= 0 || n > maxFrame {
			return fmt.Errorf("a picture of %q bytes", head.Get("Content-Length"))
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(br, b); err != nil {
			return err
		}
		on(b)
	}
}

// shrink is the JPEG b with its shorter side no longer than v's, at v's quality.
func shrink(b []byte, v level) ([]byte, error) {
	img, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	src, ok := img.(*image.YCbCr)
	if !ok {
		return nil, errors.New("not a colour picture")
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, scale(src, v.side), &jpeg.Options{Quality: v.quality}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// scale fits src's shorter side to side, each pixel the mean of those it covers. It never enlarges.
func scale(src *image.YCbCr, side int) *image.YCbCr {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	if min(w, h) <= side {
		return src
	}
	k := float64(side) / float64(min(w, h))
	dw, dh := max(2, int(float64(w)*k+.5)), max(2, int(float64(h)*k+.5))
	dst := image.NewYCbCr(image.Rect(0, 0, dw, dh), image.YCbCrSubsampleRatio420)
	cw, ch := chroma(src)
	mean(dst.Y, dst.YStride, dw, dh, src.Y, src.YStride, w, h)
	mean(dst.Cb, dst.CStride, (dw+1)/2, (dh+1)/2, src.Cb, src.CStride, cw, ch)
	mean(dst.Cr, dst.CStride, (dw+1)/2, (dh+1)/2, src.Cr, src.CStride, cw, ch)
	return dst
}

func chroma(p *image.YCbCr) (w, h int) {
	w, h = p.Rect.Dx(), p.Rect.Dy()
	switch p.SubsampleRatio {
	case image.YCbCrSubsampleRatio420:
		return (w + 1) / 2, (h + 1) / 2
	case image.YCbCrSubsampleRatio422:
		return (w + 1) / 2, h
	case image.YCbCrSubsampleRatio440:
		return w, (h + 1) / 2
	case image.YCbCrSubsampleRatio411:
		return (w + 3) / 4, h
	case image.YCbCrSubsampleRatio410:
		return (w + 3) / 4, (h + 1) / 2
	}
	return w, h
}

// mean fills dst from src, plane by plane: rows are summed into their columns first, then each column is divided out.
func mean(dst []byte, dstride, dw, dh int, src []byte, sstride, sw, sh int) {
	sums := make([]uint32, dw)
	// edge[x] is where column x starts in the source.
	edge := make([]int, dw+1)
	for x := range edge {
		edge[x] = x * sw / dw
	}
	for y := range dh {
		from, to := y*sh/dh, max(y*sh/dh+1, (y+1)*sh/dh)
		clear(sums)
		for sy := from; sy < to; sy++ {
			row := src[sy*sstride : sy*sstride+sw]
			for x := range dw {
				sum := uint32(0)
				for _, v := range row[edge[x]:max(edge[x]+1, edge[x+1])] {
					sum += uint32(v)
				}
				sums[x] += sum
			}
		}
		out := dst[y*dstride : y*dstride+dw]
		for x := range out {
			n := uint32((to - from) * max(1, edge[x+1]-edge[x]))
			out[x] = byte((sums[x] + n/2) / n)
		}
	}
}
