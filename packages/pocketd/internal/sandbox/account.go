package sandbox

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"pocketd/internal/instabox"
	"pocketd/internal/proto"
)

type Account struct {
	Key string
	// Org is the Instabox account the key belongs to.
	Org    string
	Claude string
	GitHub string
	// User is who the GitHub token belongs to.
	User proto.SandboxGitHub
	// Size is what new machines get.
	Size instabox.Size
}

// sizeOf is the size chosen from sizes, or the first when that one is gone.
func (a Account) sizeOf(sizes []instabox.Size) instabox.Size {
	if !slices.Contains(sizes, a.Size) && len(sizes) > 0 {
		return sizes[0]
	}
	return a.Size
}

type Store struct{ db *sql.DB }

func NewStore(db *sql.DB) *Store { return &Store{db} }

func (s *Store) Load() Account {
	var a Account
	var user string
	s.db.QueryRow(`SELECT api_key, org, claude_token, github_token, github_user, vcpus, mem_mib FROM sandbox_account WHERE id = 1`).Scan(&a.Key, &a.Org, &a.Claude, &a.GitHub, &user, &a.Size.VCPUs, &a.Size.MemMiB)
	json.Unmarshal([]byte(user), &a.User)
	return a
}

func (s *Store) set(assignment string, values ...any) error {
	_, err := s.db.Exec(`UPDATE sandbox_account SET `+assignment+` WHERE id = 1`, values...)
	return err
}

// Connect keeps key once Instabox takes it. Another account's is refused while there are machines, which it can't see.
func (s *Service) Connect(ctx context.Context, key string) error {
	a, err := instabox.New(s.API, key).Account(ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	saved := s.Store.Load()
	if saved.Org != "" && saved.Org != a.Org && s.anyLeft() {
		return errors.New("This key is for another Instabox account. Delete your sandboxes first, or use a key from the account they are on.")
	}
	size := saved.sizeOf(a.Sizes)
	s.free = a.Free
	return s.Store.set("api_key = ?, org = ?, vcpus = ?, mem_mib = ?", key, a.Org, size.VCPUs, size.MemMiB)
}

// Disconnect forgets the key and the sign-ins. It is refused while there are machines, which nothing here could pause or
// delete without the key.
func (s *Service) Disconnect() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.anyLeft() {
		return errors.New("Delete your sandboxes first. Instabox bills for them until then.")
	}
	return s.Store.set("api_key = '', org = '', claude_token = '', github_token = '', github_user = '', vcpus = 0, mem_mib = 0")
}

// anyLeft is whether Instabox may still have a machine; s.mu is held.
func (s *Service) anyLeft() bool { return slices.ContainsFunc(s.machines, s.exists) }

// SignOut forgets the provider's sign-in; the machines lose it as they hear.
func (s *Service) SignOut(provider string) error {
	cleared := "claude_token = ''"
	if provider == "github" {
		cleared = "github_token = '', github_user = ''"
	}
	return s.setSignIn(cleared)
}

func (s *Service) setSignIn(assignment string, values ...any) error {
	err := s.Store.set(assignment, values...)
	if err == nil {
		s.sendNow()
	}
	return err
}

func (s *Service) SetSize(size instabox.Size) error {
	return s.Store.set("vcpus = ?, mem_mib = ?", size.VCPUs, size.MemMiB)
}

// Client is nil while no key is saved.
func (s *Store) Client(api string) *instabox.Client {
	if a := s.Load(); a.Key != "" {
		return instabox.New(api, a.Key)
	}
	return nil
}

// Account is what the user sees of the account; one Instabox can't answer for still shows connected, without sizes.
func (s *Service) Account(ctx context.Context, id string) proto.SandboxAccount {
	saved := s.Store.Load()
	out := proto.NewSandboxAccount(id)
	c := s.Store.Client(s.API)
	if c == nil {
		return out
	}
	a, err := c.Account(ctx)
	if instabox.Unauthorized(err) {
		return out
	}
	out.Connected, out.Claude = true, saved.Claude != ""
	if saved.GitHub != "" {
		out.GitHub = &saved.User
	}
	if err != nil {
		return out
	}
	out.Name, out.Free = a.Name, a.Free
	offers, err := c.Offers(ctx)
	logged("offers", err)
	for _, o := range offers {
		out.Offers = append(out.Offers, proto.SandboxOffer{OS: o.OS, GPU: o.GPU, Model: o.Model, GPUMemGiB: o.GPUMem, Counts: o.Counts, VCPUs: o.VCPUs, MemMiB: o.MemMiB, DiskGiB: o.DiskGiB, Hourly: o.Hourly, Hours: o.Hours, Seats: seatsOf(instabox.Kind{OS: o.OS, GPU: o.GPU, Count: 1}, o.Size)})
	}
	s.mu.Lock()
	s.free = a.Free
	s.tellMachines()
	s.mu.Unlock()
	size := saved.sizeOf(a.Sizes)
	if size != saved.Size {
		logged("size", s.SetSize(size))
	}
	for _, z := range a.Sizes {
		out.Sizes = append(out.Sizes, proto.SandboxSize{VCPUs: z.VCPUs, MemMiB: z.MemMiB, Hourly: z.Hourly(), Chosen: z == size, Seats: seatsOf(instabox.Kind{}, z)})
	}
	slices.SortFunc(out.Sizes, func(a, b proto.SandboxSize) int {
		return cmp.Or(cmp.Compare(a.VCPUs, b.VCPUs), cmp.Compare(a.MemMiB, b.MemMiB))
	})
	return out
}
