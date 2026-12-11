package launch

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func TestBoatCredentialIsAddedUnlessTheAgentHasALoginOfItsOwn(t *testing.T) {
	printed := []byte("CLAUDE_CODE_OAUTH_TOKEN=tok\x00ANTHROPIC_BASE_URL=https://proxy.example\x00OTHER=x\x00ANTHROPIC_API_KEY=\x00")
	base := []string{"PATH=/bin", "HOME=/home/dev"}
	got := withBoatCredential(base, printed)
	want := []string{"PATH=/bin", "HOME=/home/dev", "CLAUDE_CODE_OAUTH_TOKEN=tok", "ANTHROPIC_BASE_URL=https://proxy.example"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if len(base) != 2 {
		t.Errorf("env was changed in place: %v", base)
	}
	for _, own := range []string{"ANTHROPIC_API_KEY=k", "ANTHROPIC_AUTH_TOKEN=t", "ANTHROPIC_BASE_URL=u", "CLAUDE_CODE_OAUTH_TOKEN=o", "CLAUDE_CONFIG_DIR=/acct"} {
		env := append(slices.Clone(base), own)
		if got := withBoatCredential(env, printed); !slices.Equal(got, env) {
			t.Errorf("%s: got %v, want env as it was", own, got)
		}
	}
	if got := withBoatCredential(append(slices.Clone(base), "CLAUDE_CONFIG_DIR="), printed); len(got) != 5 {
		t.Errorf("an empty CLAUDE_CONFIG_DIR is no login: %v", got)
	}
	if got := withBoatCredential(base, nil); !slices.Equal(got, base) {
		t.Errorf("a shell that printed nothing adds nothing: %v", got)
	}
}

func TestBoatCredentialIsReadFromACleanLoginShell(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash")
	}
	home := t.TempDir()
	profile := "export CLAUDE_CODE_OAUTH_TOKEN=from-login\nexport ANTHROPIC_API_KEY=\n"
	if err := os.WriteFile(filepath.Join(home, ".bash_profile"), []byte(profile), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "from-pocketd")
	got := withBoatCredential(nil, boatCredential(context.Background(), home))
	if want := []string{"CLAUDE_CODE_OAUTH_TOKEN=from-login"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
