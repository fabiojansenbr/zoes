package ghapp

import (
	"bytes"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"os/exec"
	"strings"
)

// The Keychain item that holds the App's private key. Only pocketd reads it; the key never reaches a file.
const (
	keyService = "anywhere-bots-github-app"
	keyAccount = "pocketd"
)

// SaveKey puts key in the login Keychain, replacing any key before it. The key goes to security on stdin,
// never in its argv where any process could read it, as base64 of its PKCS#1 form: one line with nothing
// to quote.
func SaveKey(key *rsa.PrivateKey) error {
	secret := base64.StdEncoding.EncodeToString(x509.MarshalPKCS1PrivateKey(key))
	cmd := exec.Command("/usr/bin/security", "-i")
	cmd.Stdin = strings.NewReader("add-generic-password -U -s " + keyService + " -a " + keyAccount + " -w " + secret + "\n")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return errors.New("couldn't save the key in the Keychain: " + strings.TrimSpace(stderr.String()))
	}
	// security -i exits 0 whatever its commands did, so the save holds only once the key reads back.
	if got, err := LoadKey(); err != nil || !got.Equal(key) {
		return errors.New("couldn't save the key in the Keychain: " + strings.TrimSpace(stderr.String()))
	}
	return nil
}

// LoadKey reads the App's private key from the Keychain.
func LoadKey() (*rsa.PrivateKey, error) {
	out, err := exec.Command("/usr/bin/security", "find-generic-password", "-s", keyService, "-a", keyAccount, "-w").Output()
	if err != nil {
		return nil, errors.New("the GitHub App's key isn't in the Keychain")
	}
	der, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(out)))
	if err != nil {
		return nil, errors.New("the GitHub App's key in the Keychain is damaged")
	}
	return x509.ParsePKCS1PrivateKey(der)
}

// ClearKey removes the App's private key from the Keychain; no key there is no error.
func ClearKey() error {
	err := exec.Command("/usr/bin/security", "delete-generic-password", "-s", keyService, "-a", keyAccount).Run()
	var exit *exec.ExitError
	// 44 is errSecItemNotFound.
	if errors.As(err, &exit) && exit.ExitCode() == 44 {
		return nil
	}
	return err
}
