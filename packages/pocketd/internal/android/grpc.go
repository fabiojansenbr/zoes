package android

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// The emulator serves android.emulation.control.EmulatorController on loopback. The few calls Zoes makes are framed
// here by hand, which keeps gRPC and protobuf out of pocketd.
const controller = "/android.emulation.control.EmulatorController/"

// maxMessage bounds one reply: a raw frame of the largest screen Zoes asks for is far below it.
const maxMessage = 64 << 20

type client struct {
	base  string
	token string
	http  *http.Client
}

func newClient(port int, token string) *client {
	p := new(http.Protocols)
	p.SetUnencryptedHTTP2(true)
	return &client{base: fmt.Sprintf("http://127.0.0.1:%d", port), token: token,
		http: &http.Client{Transport: &http.Transport{Protocols: p, HTTP2: &http.HTTP2Config{MaxReceiveBufferPerStream: 4 << 20, MaxReceiveBufferPerConnection: 4 << 20}}}}
}

func (c *client) close() { c.http.CloseIdleConnections() }

// call sends one message and reads one back.
func (c *client) call(ctx context.Context, method string, msg []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var out []byte
	err := c.stream(ctx, method, msg, func(b []byte) error { out = bytes.Clone(b); return nil })
	return out, err
}

// stream sends one message and gives each reply to on until the server ends, on fails or ctx does. The slice on gets
// is reused for the next reply.
func (c *client) stream(ctx context.Context, method string, msg []byte, on func([]byte) error) error {
	body := make([]byte, 5, 5+len(msg))
	binary.BigEndian.PutUint32(body[1:], uint32(len(msg)))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+controller+method, bytes.NewReader(append(body, msg...)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/grpc")
	req.Header.Set("TE", "trailers")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("the emulator answered %s", res.Status)
	}
	var head [5]byte
	var buf []byte
	for {
		if _, err := io.ReadFull(res.Body, head[:]); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return err
		}
		n := binary.BigEndian.Uint32(head[1:])
		if n > maxMessage {
			return errors.New("the emulator sent an oversized reply")
		}
		if uint32(cap(buf)) < n {
			buf = make([]byte, n)
		}
		buf = buf[:n]
		if _, err := io.ReadFull(res.Body, buf); err != nil {
			return err
		}
		if err := on(buf); err != nil {
			return err
		}
	}
	// A refused call answers in the headers, one that began in the trailers.
	for _, h := range []http.Header{res.Header, res.Trailer} {
		if s := h.Get("Grpc-Status"); s != "" && s != "0" {
			why, _ := url.PathUnescape(h.Get("Grpc-Message"))
			return fmt.Errorf("the emulator refused: %s (%s)", why, s)
		}
	}
	return nil
}

// msg builds a protobuf message. A zero value is left out, as proto3 does.
type msg []byte

func (m msg) int(field int, v int64) msg {
	if v == 0 {
		return m
	}
	m = binary.AppendUvarint(m, uint64(field)<<3)
	return binary.AppendUvarint(m, uint64(v))
}

func (m msg) bytes(field int, v []byte) msg {
	m = binary.AppendUvarint(m, uint64(field)<<3|2)
	m = binary.AppendUvarint(m, uint64(len(v)))
	return append(m, v...)
}

func (m msg) string(field int, v string) msg {
	if v == "" {
		return m
	}
	return m.bytes(field, []byte(v))
}

// fields walks a message's top level: n for a varint, data for a length-delimited field.
func fields(b []byte, on func(field int, n uint64, data []byte)) error {
	bad := errors.New("the emulator sent a malformed reply")
	for len(b) > 0 {
		key, k := binary.Uvarint(b)
		if k <= 0 {
			return bad
		}
		b = b[k:]
		field := int(key >> 3)
		switch key & 7 {
		case 0:
			v, k := binary.Uvarint(b)
			if k <= 0 {
				return bad
			}
			b = b[k:]
			on(field, v, nil)
		case 1, 5:
			n := 8
			if key&7 == 5 {
				n = 4
			}
			if len(b) < n {
				return bad
			}
			b = b[n:]
		case 2:
			n, k := binary.Uvarint(b)
			if k <= 0 || n > uint64(len(b)-k) {
				return bad
			}
			on(field, 0, b[k:k+int(n)])
			b = b[k+int(n):]
		default:
			return bad
		}
	}
	return nil
}
