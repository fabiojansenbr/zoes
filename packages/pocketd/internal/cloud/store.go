// Package cloud signs pocketd in to Zoes Cloud and reports this machine to it. The row it keeps in pocketd.db
// holds the device's refresh token and the machine's key, which lives beside the host id so the two go together.
package cloud

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
)

// Row is the cloud table's one row. It never leaves this package's callers as wire data: status types copy the
// fields they show.
type Row struct {
	API          string
	DeviceID     string
	RefreshToken string
	// Addresses and Fingerprint are what the api last accepted for this device.
	Addresses   []string
	Fingerprint string
	ReportedAt  time.Time
}

// SignedIn is a held refresh token, not a row: logging out or being signed out keeps the row for its key.
func (r Row) SignedIn() bool { return r.RefreshToken != "" }

type Store struct{ db *sql.DB }

func NewStore(db *sql.DB) *Store { return &Store{db} }

func (s *Store) Get() (Row, error) {
	var r Row
	var addrs string
	var at int64
	err := s.db.QueryRow(`SELECT api_url, device_id, refresh_token, reported_addresses, reported_fingerprint, reported_at FROM cloud WHERE id = 1`).
		Scan(&r.API, &r.DeviceID, &r.RefreshToken, &addrs, &r.Fingerprint, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return Row{}, nil
	}
	if err != nil {
		return Row{}, err
	}
	if err := json.Unmarshal([]byte(addrs), &r.Addresses); err != nil {
		r.Addresses = nil
	}
	r.ReportedAt = time.Unix(at, 0)
	return r, nil
}

// SaveLogin stores a new device and forgets what the last one reported, so the next report goes out at once.
// It makes the machine key if there is none and never replaces one.
func (s *Store) SaveLogin(api, deviceID, refreshToken string) error {
	if _, _, err := s.Identity(); err != nil {
		return err
	}
	_, err := s.db.Exec(`UPDATE cloud SET api_url = ?, device_id = ?, refresh_token = ?, reported_addresses = '[]', reported_fingerprint = '', reported_at = 0 WHERE id = 1`,
		api, deviceID, refreshToken)
	return err
}

// Logout forgets the device but keeps the machine key: the key and the host id survive or go together.
func (s *Store) Logout() error {
	_, err := s.db.Exec(`UPDATE cloud SET api_url = '', device_id = '', refresh_token = '', reported_addresses = '[]', reported_fingerprint = '', reported_at = 0 WHERE id = 1`)
	return err
}

// ClearRefresh drops the token of deviceID once the api has signed it out. A newer login's token stays.
func (s *Store) ClearRefresh(deviceID string) error {
	_, err := s.db.Exec(`UPDATE cloud SET refresh_token = '', reported_addresses = '[]', reported_fingerprint = '', reported_at = 0 WHERE id = 1 AND device_id = ?`, deviceID)
	return err
}

// SetReported records what the api accepted from deviceID.
func (s *Store) SetReported(deviceID string, addrs []string, fingerprint string, at time.Time) error {
	if addrs == nil {
		addrs = []string{}
	}
	raw, _ := json.Marshal(addrs)
	_, err := s.db.Exec(`UPDATE cloud SET reported_addresses = ?, reported_fingerprint = ?, reported_at = ? WHERE id = 1 AND device_id = ?`,
		string(raw), fingerprint, at.Unix(), deviceID)
	return err
}

// Identity is the machine's public key as base64 SPKI DER, and its SHA-256 as hex. It makes the key (ECDSA P-256,
// PKCS#8, which rustls, Go and iOS all read) on first use.
func (s *Store) Identity() (publicKey, fingerprint string, err error) {
	var der []byte
	if err := s.db.QueryRow(`SELECT machine_key FROM cloud WHERE id = 1`).Scan(&der); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", "", err
	}
	if len(der) == 0 {
		if der, err = s.insertKey(); err != nil {
			return "", "", err
		}
	}
	parsed, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return "", "", err
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return "", "", errors.New("machine key isn't ECDSA")
	}
	spki, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256(spki)
	return base64.StdEncoding.EncodeToString(spki), hex.EncodeToString(sum[:]), nil
}

func (s *Store) insertKey() ([]byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	// Two processes can race to the first key; the loser keeps the winner's, which the api may already know.
	if _, err := s.db.Exec(`INSERT INTO cloud (id, machine_key) VALUES (1, ?) ON CONFLICT (id) DO NOTHING`, der); err != nil {
		return nil, err
	}
	var kept []byte
	err = s.db.QueryRow(`SELECT machine_key FROM cloud WHERE id = 1`).Scan(&kept)
	return kept, err
}
