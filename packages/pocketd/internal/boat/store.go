package boat

import (
	"database/sql"
	"time"
)

// Session is the signed-in account's tokens, as saved.
type Session struct {
	Refresh string
	Access  string
	Expires time.Time
	// Scope is what the user allowed, which may be fewer than Scopes.
	Scope   string
	Account string
}

// Store keeps the account's OAuth session in the state db.
type Store struct{ db *sql.DB }

func NewStore(db *sql.DB) *Store { return &Store{db} }

// Load is the saved session; its Refresh is empty when nobody is signed in.
func (s *Store) Load() Session {
	var out Session
	var expires int64
	s.db.QueryRow(`SELECT refresh_token, access_token, expires_at, scope, account FROM boat WHERE id = 1`).
		Scan(&out.Refresh, &out.Access, &expires, &out.Scope, &out.Account)
	if expires > 0 {
		out.Expires = time.Unix(expires, 0)
	}
	return out
}

// Save writes all of the session in one statement, so a refresh token is never kept with another's access token.
func (s *Store) Save(v Session) error {
	var expires int64
	if !v.Expires.IsZero() {
		expires = v.Expires.Unix()
	}
	_, err := s.db.Exec(`UPDATE boat SET refresh_token = ?, access_token = ?, expires_at = ?, scope = ?, account = ? WHERE id = 1`,
		v.Refresh, v.Access, expires, v.Scope, v.Account)
	return err
}

func (s *Store) Clear() error { return s.Save(Session{}) }

// Connected is whether anyone is signed in.
func (s *Store) Connected() bool {
	var n int
	s.db.QueryRow(`SELECT count(*) FROM boat WHERE id = 1 AND refresh_token != ''`).Scan(&n)
	return n > 0
}
