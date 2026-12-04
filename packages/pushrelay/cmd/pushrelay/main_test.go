package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheRelayConfiguresFromItsEnvironment(t *testing.T) {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKCS8PrivateKey(k)
	path := filepath.Join(t.TempDir(), "AuthKey.p8")
	os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600)
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	vars := map[string]string{"APNS_KEY_P8": path, "APNS_KEY_ID": "K", "APNS_TEAM_ID": "T", "SEAL_KEY": key, "MAC_KEY": key}
	srv, listen, err := configure(func(k string) string { return vars[k] })
	if err != nil || listen != ":8080" || strings.Join(srv.Bundles, ",") != "dev.mingo.anywhere" {
		t.Fatalf("%v %q", err, listen)
	}
	vars["MAC_KEY"] = "short"
	if _, _, err := configure(func(k string) string { return vars[k] }); err == nil || !strings.Contains(err.Error(), "MAC_KEY") {
		t.Fatalf("%v", err)
	}
}

func TestTheBundlesTheRelayPushesToComeFromBUNDLE_IDSOrTheOldBUNDLE_ID(t *testing.T) {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKCS8PrivateKey(k)
	path := filepath.Join(t.TempDir(), "AuthKey.p8")
	os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600)
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	base := map[string]string{"APNS_KEY_P8": path, "APNS_KEY_ID": "K", "APNS_TEAM_ID": "T", "SEAL_KEY": key, "MAC_KEY": key}
	for name, c := range map[string]struct{ ids, id, want string }{
		"a list, in order":               {"a.b, a.b.dev", "", "a.b,a.b.dev"},
		"the list wins over the old one": {"a.b.dev", "a.b", "a.b.dev"},
		"the old variable alone":         {"", "a.b", "a.b"},
		"blanks are dropped":             {" , a.b ,, ", "", "a.b"},
		"nothing set":                    {"", "", "dev.mingo.anywhere"},
	} {
		vars := map[string]string{"BUNDLE_IDS": c.ids, "BUNDLE_ID": c.id}
		for k, v := range base {
			vars[k] = v
		}
		srv, _, err := configure(func(k string) string { return vars[k] })
		if err != nil || strings.Join(srv.Bundles, ",") != c.want {
			t.Errorf("%s: %v", name, err)
		}
	}
}
