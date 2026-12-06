package e2e

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"

	"pocketd/internal/ops"
	lanreach "pocketd/internal/reach"
)

func dialLAN(address, pin string) (*websocket.Conn, error) {
	conf := &tls.Config{
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true, // the pin below is the check: the certificate is self-signed
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			cert, err := x509.ParseCertificate(raw[0])
			if err != nil {
				return err
			}
			if base64.StdEncoding.EncodeToString(cert.RawSubjectPublicKeyInfo) != pin {
				return errors.New("wrong key")
			}
			return nil
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "wss://"+address, &websocket.DialOptions{HTTPClient: &http.Client{Transport: &http.Transport{TLSClientConfig: conf}}})
	return ws, err
}

func TestAPhoneOnTheMacsNetworkSaysHelloOverPinnedTLS(t *testing.T) {
	if len(lanreach.SystemLANAddrs()) == 0 {
		t.Skip("this machine has no private IPv4 address")
	}
	h := Start(t)
	owner := h.Ops()
	owner.Send(ops.Msg{Op: "pair.begin", Text: fmt.Sprintf("127.0.0.1:%d", h.Port)})
	begin, _ := owner.Recv()
	p := h.Dial()
	p.Send(map[string]any{"type": "pair", "id": "p", "code": begin.Pair.Code, "name": "iPhone", "platform": "ios", "protocol": map[string]any{"min": 3, "max": 3}})
	token := p.WaitFor("pair.ok", func(m Message) bool { return m.Type == "pair.ok" }).Token
	hello := map[string]any{"type": "hello", "id": "h", "token": token, "clientId": "e2e", "protocolVersion": 3, "caps": []string{}}

	p = h.Dial()
	p.Send(hello)
	if ok := p.WaitFor("hello.ok", func(m Message) bool { return m.Type == "hello.ok" }); len(ok.LAN) != 0 || ok.Pin != "" {
		t.Fatalf("loopback mode names LAN %v pin %q", ok.LAN, ok.Pin)
	}

	if out, code := h.Pocketd("config", "set", "listen", "auto"); code != 0 {
		t.Fatalf("config set listen auto: %s", out)
	}
	p = h.Dial()
	p.Send(hello)
	ok := p.WaitFor("hello.ok", func(m Message) bool { return m.Type == "hello.ok" })
	if len(ok.LAN) == 0 || ok.Pin == "" {
		t.Fatalf("auto mode names LAN %v pin %q", ok.LAN, ok.Pin)
	}
	address := ok.LAN[0]
	if _, port, _ := net.SplitHostPort(address); port != fmt.Sprint(h.Port) {
		t.Fatalf("LAN %s isn't on the phone port %d", address, h.Port)
	}

	ws, err := dialLAN(address, ok.Pin)
	if err != nil {
		t.Fatalf("pinned dial %s: %v", address, err)
	}
	lanPhone := &Phone{t: t, ws: ws}
	t.Cleanup(func() { ws.CloseNow() })
	lanPhone.Send(hello)
	lanPhone.WaitFor("hello.ok over LAN", func(m Message) bool { return m.Type == "hello.ok" })
	t.Logf("hello.ok over wss://%s pinned to %s", address, ok.Pin[:16])

	if _, err := dialLAN(address, base64.StdEncoding.EncodeToString([]byte("another key"))); err == nil {
		t.Fatal("a certificate with another key was accepted")
	}
	if _, _, err := websocket.Dial(context.Background(), "ws://"+address, nil); err == nil {
		t.Fatal("the LAN address speaks plain ws")
	}

	if out, code := h.Pocketd("config", "set", "listen", "loopback"); code != 0 {
		t.Fatalf("config set listen loopback: %s", out)
	}
	if c, err := net.DialTimeout("tcp", address, time.Second); err == nil {
		c.Close()
		t.Fatalf("%s still accepts in loopback mode", address)
	}
}
