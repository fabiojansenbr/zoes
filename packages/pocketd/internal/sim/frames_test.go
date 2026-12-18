package sim

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func picture(t testing.TB, w, h int, c color.Color) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range w * h {
		img.Set(i%w, i/w, c)
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// film is a phone whose screen shows each picture put on it.
type film struct {
	phone
	show chan []byte
}

func (f *film) Serve(w http.ResponseWriter, r *http.Request, _, what string) {
	for {
		select {
		case b := <-f.show:
			fmt.Fprintf(w, "--frame\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n%s\r\n", len(b), b)
		case <-r.Context().Done():
			return
		}
	}
}

func watchFilm(t *testing.T) (*film, func() image.Image, func()) {
	f := &film{phone: phone{udid: "P"}, show: make(chan []byte)}
	s := With(t.TempDir(), f)
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	ws, _, err := websocket.Dial(ctx, strings.Replace(srv.URL, "http", "ws", 1)+s.Path()+"helper/P/frames", nil)
	if err != nil {
		t.Fatal(err)
	}
	ws.SetReadLimit(1 << 20)
	t.Cleanup(func() { ws.CloseNow() })
	recv := func() image.Image {
		_, b, err := ws.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		img, err := jpeg.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	return f, recv, func() { ws.Write(ctx, websocket.MessageText, nil) }
}

func grey(img image.Image) int {
	r, _, _, _ := img.At(img.Bounds().Dx()/2, img.Bounds().Dy()/2).RGBA()
	return int(r >> 8)
}

func TestAViewerThatFallsBehindIsSentTheNewestPictureNotTheQueue(t *testing.T) {
	f, recv, ack := watchFilm(t)
	for i := range 20 {
		f.show <- picture(t, 200, 400, color.Gray{Y: uint8(i * 10)})
		time.Sleep(10 * time.Millisecond)
	}
	for range inFlight {
		recv()
	}
	ack()
	if got := grey(recv()); got < 185 {
		t.Fatalf("a picture of grey %d, not the last one shown, 190", got)
	}
}

func TestAScreenThatStopsMovingIsSentOnceMoreSharp(t *testing.T) {
	f, recv, ack := watchFilm(t)
	f.show <- picture(t, 1200, 2400, color.White)
	if w := recv().Bounds().Dx(); w != levels[2].side {
		t.Fatalf("first sent %d wide", w)
	}
	ack()
	if w := recv().Bounds().Dx(); w != sharp.side {
		t.Fatalf("then sent %d wide", w)
	}
}

func TestPicturesShrinkWhenTheyQueueAndGrowWhenTheyDont(t *testing.T) {
	now := time.Unix(0, 0)
	p := newPace()
	trip := func(d time.Duration, big bool) {
		p.left(now, big)
		now = now.Add(d)
		p.arrived(now)
	}
	trip(150*time.Millisecond, false)
	start := p.at
	trip(900*time.Millisecond, true)
	if p.at != start {
		t.Fatal("the sharp picture's own time shrank the rest")
	}
	trip(600*time.Millisecond, false)
	if p.at != start-1 {
		t.Fatalf("at %d after a slow one, from %d", p.at, start)
	}
	for range 30 * len(levels) {
		trip(160*time.Millisecond, false)
	}
	if p.at != len(levels)-1 {
		t.Fatalf("at %d after a run of quick ones", p.at)
	}
}

func TestAPictureShrinksToItsShorterSideWithItsColours(t *testing.T) {
	b, err := shrink(picture(t, 1206, 2622, color.RGBA{200, 40, 90, 255}), level{480, 80})
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	r, g, bl, _ := img.At(240, 1000).RGBA()
	if got := img.Bounds().Size(); got != image.Pt(480, 1044) || absInt(int(r>>8)-200) > 4 || absInt(int(g>>8)-40) > 4 || absInt(int(bl>>8)-90) > 4 {
		t.Fatalf("%v, %d %d %d", got, r>>8, g>>8, bl>>8)
	}
}

func absInt(v int) int { return max(v, -v) }

func BenchmarkShrink(b *testing.B) {
	p := picture(b, 1206, 2622, color.White)
	for b.Loop() {
		shrink(p, levels[2])
	}
}

func TestAScreenThatKeepsMovingIsMeasuredAgainAfterASharpPicture(t *testing.T) {
	now := time.Unix(0, 0)
	p := newPace()
	start := p.at
	// Two are always on their way, one of them once a sharp one, on a link that takes far too long.
	p.left(now, false)
	p.left(now, true)
	for range 6 {
		now = now.Add(600 * time.Millisecond)
		p.arrived(now)
		p.left(now, false)
	}
	if p.at >= start {
		t.Fatalf("still at %d: nothing was measured after the sharp picture", p.at)
	}
}
