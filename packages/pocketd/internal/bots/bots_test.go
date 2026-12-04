package bots

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// frontmatter is the key: value lines between an agent file's --- fences.
func frontmatter(t *testing.T, raw []byte) map[string]string {
	t.Helper()
	head, ok := strings.CutPrefix(string(raw), "---\n")
	head, _, found := strings.Cut(head, "\n---")
	if !ok || !found {
		t.Fatalf("no frontmatter in %q", raw)
	}
	out := map[string]string{}
	for line := range strings.Lines(head) {
		if k, v, ok := strings.Cut(line, ":"); ok {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out
}

func TestEveryRoleHasAnAgentFileNamedForItOnItsModel(t *testing.T) {
	models := map[Role]string{PM: "opus", TechLead: "opus", Designer: "opus", Dev: "sonnet", QA: "sonnet", DevOps: "sonnet"}
	if len(models) != len(Roles) {
		t.Fatalf("roles %v, models for %v", Roles, models)
	}
	for _, r := range Roles {
		raw, err := embedded.ReadFile("plugin/agents/" + string(r.ID) + ".md")
		if err != nil {
			t.Fatalf("%s: %v", r.ID, err)
		}
		fm := frontmatter(t, raw)
		if fm["name"] != string(r.ID) || fm["model"] != models[r.ID] || fm["description"] == "" {
			t.Errorf("%s: %v", r.ID, fm)
		}
	}
}

func TestEveryAgentFileIsARole(t *testing.T) {
	entries, err := fs.ReadDir(embedded, "plugin/agents")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if _, err := ParseRole(strings.TrimSuffix(e.Name(), ".md")); err != nil || !strings.HasSuffix(e.Name(), ".md") {
			t.Errorf("agents/%s has no role: %v", e.Name(), err)
		}
	}
	if len(entries) != len(Roles) {
		t.Errorf("%d agent files for %d roles", len(entries), len(Roles))
	}
}

func TestEverySkillIsNamedForItsFolder(t *testing.T) {
	entries, err := fs.ReadDir(embedded, "plugin/skills")
	if err != nil || len(entries) == 0 {
		t.Fatalf("%v %v", entries, err)
	}
	for _, e := range entries {
		raw, err := embedded.ReadFile("plugin/skills/" + e.Name() + "/SKILL.md")
		if err != nil {
			t.Fatal(err)
		}
		if fm := frontmatter(t, raw); fm["name"] != e.Name() || fm["description"] == "" {
			t.Errorf("skills/%s: %v", e.Name(), fm)
		}
	}
}

func TestThePMCantBeHired(t *testing.T) {
	if _, err := ParseHireable("pm"); err == nil {
		t.Fatal("hired the PM")
	}
	if r, err := ParseHireable("qa"); err != nil || r != QA {
		t.Fatalf("%q %v", r, err)
	}
	if _, err := ParseRole("intern"); err == nil {
		t.Fatal("parsed a role there isn't")
	}
	for _, s := range Hireable() {
		if s.ID == PM {
			t.Fatal("the PM is hireable")
		}
	}
}

func TestATeamIsReadBackFromItsFolderOnly(t *testing.T) {
	teams := filepath.Join(t.TempDir(), TeamsDir)
	id := "team-a1b2c3"
	if got, ok := TeamIn(TeamDir(teams, id)); !ok || got != id {
		t.Fatalf("%q %v", got, ok)
	}
	for _, dir := range []string{filepath.Join(t.TempDir(), id), filepath.Join(teams, "notes"), filepath.Join(teams, "team-A")} {
		if got, ok := TeamIn(dir); ok {
			t.Errorf("%s read as team %q", dir, got)
		}
	}
	if strings.Contains(TeamPrompt(id, TeamDir(teams, id)), "'") {
		t.Fatal("the team prompt has an apostrophe, which a resume refuses")
	}
}

func TestExtractWritesThePluginWithTheGuardInItsHooks(t *testing.T) {
	dir, err := Extract(t.TempDir(), "'/bin/pocketd' guard '/s/teams'")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{".claude-plugin/plugin.json", "agents/pm.md", "skills/agency-process/SKILL.md"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Error(err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(dir, hooksFile))
	if err != nil {
		t.Fatal(err)
	}
	var hooks struct {
		Hooks map[string][]struct {
			Matcher string
			Hooks   []struct{ Type, Command string }
		}
	}
	if err := json.Unmarshal(raw, &hooks); err != nil {
		t.Fatal(err)
	}
	pre := hooks.Hooks["PreToolUse"]
	if len(pre) != 1 || pre[0].Matcher != guarded || len(pre[0].Hooks) != 1 || pre[0].Hooks[0].Command != "'/bin/pocketd' guard '/s/teams'" {
		t.Fatalf("%s", raw)
	}
}

func TestExtractingTheSameContentAgainWritesNothing(t *testing.T) {
	root := t.TempDir()
	dir, err := Extract(root, "guard")
	if err != nil {
		t.Fatal(err)
	}
	pm := filepath.Join(dir, "agents", "pm.md")
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(pm, old, old); err != nil {
		t.Fatal(err)
	}
	again, err := Extract(root, "guard")
	if err != nil || again != dir {
		t.Fatalf("%q %v", again, err)
	}
	if st, _ := os.Stat(pm); !st.ModTime().Equal(old) {
		t.Fatalf("pm.md was written again at %v", st.ModTime())
	}
	other, err := Extract(root, "another guard")
	if err != nil || other == dir {
		t.Fatalf("a different hook shares the folder: %q %v", other, err)
	}
	if entries, _ := os.ReadDir(root); len(entries) != 2 {
		t.Fatalf("%v", entries)
	}
}
