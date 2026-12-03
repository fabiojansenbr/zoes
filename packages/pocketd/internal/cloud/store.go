// Package cloud signs pocketd in to Zoes Cloud and reports this machine to it. The row it keeps in pocketd.db
// holds the device's refresh token and the machine's key, which lives beside the host id so the two go together.
package cloud

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"time"
)

// Row is the cloud table's one row. It never leaves this package's callers as wire data: status types copy the
// fields they show.
type Row struct {
	API          string
	DeviceID     string
	RefreshToken string
	UserID       string
	// Account is the signed-in account, empty when the api hasn't been asked yet.
	Account Account
	// SignedOut is who signed this device out, empty when it wasn't signed out by another device.
	SignedOut SignedOut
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
	err := s.db.QueryRow(`SELECT api_url, device_id, refresh_token, user_id, account_login, account_provider, account_since, signed_out_by, signed_out_at, reported_addresses, reported_fingerprint, reported_at FROM cloud WHERE id = 1`).
		Scan(&r.API, &r.DeviceID, &r.RefreshToken, &r.UserID, &r.Account.Login, &r.Account.Provider, &r.Account.Since, &r.SignedOut.By, &r.SignedOut.At, &addrs, &r.Fingerprint, &at)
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

func (s *Store) SaveLogin(api, deviceID, refreshToken string) error {
	if _, _, err := s.Identity(); err != nil {
		return err
	}
	_, err := s.db.Exec(`UPDATE cloud SET api_url = ?, device_id = ?, refresh_token = ?, user_id = '', account_login = '', account_provider = '', account_since = 0, signed_out_by = '', signed_out_at = 0, reported_addresses = '[]', reported_fingerprint = '', reported_at = 0 WHERE id = 1`,
		api, deviceID, refreshToken)
	return err
}

// Logout keeps the machine key: the key and the host id survive or go together. It forgets only deviceID, the one
// the caller read, so a login that stored a newer device meanwhile stays.
func (s *Store) Logout(deviceID string) error {
	_, err := s.db.Exec(`UPDATE cloud SET api_url = '', device_id = '', refresh_token = '', user_id = '', account_login = '', account_provider = '', account_since = 0, signed_out_by = '', signed_out_at = 0, reported_addresses = '[]', reported_fingerprint = '', reported_at = 0 WHERE id = 1 AND device_id = ?`, deviceID)
	return err
}

// ClearRefresh drops the token of deviceID once the api has signed it out. A newer login's token stays.
func (s *Store) ClearRefresh(deviceID string) error {
	_, err := s.db.Exec(`UPDATE cloud SET refresh_token = '', user_id = '', account_login = '', account_provider = '', account_since = 0, reported_addresses = '[]', reported_fingerprint = '', reported_at = 0 WHERE id = 1 AND device_id = ?`, deviceID)
	return err
}

// SetUser keeps the account of deviceID, so a newer login's row stays as it is.
func (s *Store) SetUser(deviceID, userID string) error {
	_, err := s.db.Exec(`UPDATE cloud SET user_id = ? WHERE id = 1 AND device_id = ?`, userID, deviceID)
	return err
}

// SetAccount keeps the account of deviceID, so a newer login's row stays as it is.
func (s *Store) SetAccount(deviceID string, a Account) error {
	_, err := s.db.Exec(`UPDATE cloud SET account_login = ?, account_provider = ?, account_since = ? WHERE id = 1 AND device_id = ?`,
		a.Login, a.Provider, a.Since, deviceID)
	return err
}

// DropSignedOut is ClearRefresh for a device the api signed out, which keeps who did it when err says so. now stands
// in for a time the api didn't give.
func (s *Store) DropSignedOut(deviceID string, err error, now time.Time) error {
	if err := s.ClearRefresh(deviceID); err != nil {
		return err
	}
	var notice *SignedOutError
	if !errors.As(err, &notice) {
		return nil
	}
	at := notice.At
	if at == 0 {
		at = now.UnixMilli()
	}
	_, xerr := s.db.Exec(`UPDATE cloud SET signed_out_by = ?, signed_out_at = ? WHERE id = 1 AND device_id = ?`, notice.By, at, deviceID)
	return xerr
}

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
	key, err := s.machineKey()
	if err != nil {
		return "", "", err
	}
	spki, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256(spki)
	return base64.StdEncoding.EncodeToString(spki), hex.EncodeToString(sum[:]), nil
}

func (s *Store) machineKey() (*ecdsa.PrivateKey, error) {
	var der []byte
	if err := s.db.QueryRow(`SELECT machine_key FROM cloud WHERE id = 1`).Scan(&der); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if len(der) == 0 {
		var err error
		if der, err = s.insertKey(); err != nil {
			return nil, err
		}
	}
	parsed, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, err
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("machine key isn't ECDSA")
	}
	return key, nil
}

// Certificate is a self-signed certificate for the machine key, so a client that pins the key Identity reports knows
// it reached this machine. It carries no name: the key is the identity.
func (s *Store) Certificate() (tls.Certificate, error) {
	key, err := s.machineKey()
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return tls.Certificate{}, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "pocketd"},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.AddDate(10, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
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
