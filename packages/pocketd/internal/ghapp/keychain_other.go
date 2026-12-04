//go:build !darwin

package ghapp

import (
	"crypto/rsa"
	"errors"
)

var errNoKeychain = errors.New("the GitHub App's key is kept in the macOS Keychain, and bots run only on a Mac")

// SaveKey needs the macOS Keychain.
func SaveKey(*rsa.PrivateKey) error { return errNoKeychain }

// LoadKey needs the macOS Keychain.
func LoadKey() (*rsa.PrivateKey, error) { return nil, errNoKeychain }

// ClearKey has no key to clear off a Mac.
func ClearKey() error { return nil }
