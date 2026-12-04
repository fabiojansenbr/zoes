package bots

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func bash(cmd string) json.RawMessage {
	b, _ := json.Marshal(map[string]string{"command": cmd})
	return b
}

func file(path string) json.RawMessage {
	b, _ := json.Marshal(map[string]string{"file_path": path})
	return b
}

// on is a Git whose every folder has branch checked out, but the folders under /main, which have main, and
// whose every folder holds the tags v1 and release/v2.
func on(branch string) Git {
	return Git{
		Branch: func(dir string) string {
			if strings.HasPrefix(dir, "/main") {
				return "main"
			}
			return branch
		},
		Tag: func(_, name string) (bool, bool) {
			return name == "v1" || name == "release/v2", true
		},
	}
}

func TestTheGuardDeniesWhatTheClientDoesAndLetsTheRestThrough(t *testing.T) {
	queries := t.TempDir()
	if err := os.WriteFile(filepath.Join(queries, "merge.graphql"), []byte("mutation { mergePullRequest(input: {}) { clientMutationId } }"), 0o600); err != nil {
		t.Fatal(err)
	}
	onMain, onFeature := on("main"), on("feat/login")
	upstreamMain := Git{Branch: onFeature.Branch, PushesTo: func(string, string) string { return "main" }}
	for _, c := range []struct {
		name, cmd string
		git       Git
		deny      string
	}{
		{"a merge", "gh pr merge 12 --squash", onFeature, denyMerge},
		{"a merge left to happen on its own", "gh pr merge 12 --auto --squash", onFeature, denyMerge},
		{"a merge in another repo", "gh -R o/r pr merge 12", onFeature, denyMerge},
		{"a merge after a check", "gh pr checks 12 && gh pr merge 12", onFeature, denyMerge},
		{"a merge in an if", "if gh pr merge 12 --squash; then echo merged; fi", onFeature, denyMerge},
		{"a merge once the checks pass", "if gh pr checks 12; then gh pr merge 12 --squash; fi", onFeature, denyMerge},
		{"a merge in a loop", "for pr in 12 13; do gh pr merge $pr --squash; done", onFeature, denyMerge},
		{"a merge in braces", "gh pr checks 12 --watch && { gh pr merge 12 --squash; }", onFeature, denyMerge},
		{"a merge through bash -c", `bash -c "gh pr merge 12"`, onFeature, denyMerge},
		{"a merge through bash -lc", `bash -lc "gh pr merge 12 --squash"`, onFeature, denyMerge},
		{"a merge through eval", "eval 'gh pr merge 12'", onFeature, denyMerge},
		{"a merge under timeout", "timeout 600 gh pr merge 12 --squash", onFeature, denyMerge},
		{"a merge under env by its path", "/usr/bin/env gh pr merge 12", onFeature, denyMerge},
		{"a merge by gh's path", "/opt/homebrew/bin/gh pr merge 12", onFeature, denyMerge},
		{"a merge fed by xargs", "gh pr list --json number -q '.[].number' | xargs -n1 gh pr merge --squash", onFeature, denyMerge},
		{"a merge split over two lines", "gh pr \\\n  merge 12 --squash", onFeature, denyMerge},
		{"a merge in a $( )", "echo $(gh pr merge 12)", onFeature, denyMerge},
		{"a merge through an alias", "gh alias set land 'pr merge' && gh land 12", onFeature, denyMerge},
		{"a merge through the API", "gh api -X PUT repos/o/r/pulls/12/merge", onFeature, denyMerge},
		{"a branch merged into main through the API", "gh api -X POST repos/o/r/merges -f base=main -f head=feat/login", onFeature, denyMerge},
		{"a branch merged through the API by its fields", "gh api repos/o/r/merges -f base=main -f head=feat/login", onFeature, denyMerge},
		{"a merge through GraphQL", `gh api graphql -f query='mutation { mergePullRequest(input: {}) { clientMutationId } }'`, onFeature, denyMerge},
		{"a branch merged through GraphQL", `gh api graphql -f query='mutation { mergeBranch(input: {repositoryId: "R_1", base: "main", head: "feat/login"}) { clientMutationId } }'`, onFeature, denyMerge},
		{"a pull request queued through GraphQL", `gh api graphql -f query='mutation { enqueuePullRequest(input: {pullRequestId: "PR_1"}) { clientMutationId } }'`, onFeature, denyMerge},
		{"a merge read from a GraphQL file", "cd " + queries + " && gh api graphql -F query=@merge.graphql -f id=PR_1", onFeature, denyMerge},
		{"a GraphQL file the guard can't open", "gh api graphql -F query=@" + filepath.Join(queries, "gone.graphql"), onFeature, denyUnread},
		{"a GraphQL query in a variable", `gh api graphql -f query="$Q"`, onFeature, denyUnread},
		{"main moved through the refs API", "gh api -X PATCH repos/o/r/git/refs/heads/main -f sha=0123abc -F force=true", onFeature, denyMain},
		{"main moved through GraphQL", `gh api graphql -f query='mutation { updateRef(input: {refId: "R", oid: "0"}) { clientMutationId } }'`, onFeature, denyMain},
		{"a push to main", "git push origin main", onFeature, denyMain},
		{"a push to master by refspec", "git push origin HEAD:refs/heads/master", onFeature, denyMain},
		{"a push of HEAD to main by refspec", "git push origin HEAD:main", onFeature, denyMain},
		{"a forced push to main", "git -C /w push -f origin +feat:main", onFeature, denyMain},
		{"a push to heads/main", "git push origin feat:heads/main", onFeature, denyMain},
		{"a push deleting main", "git push origin :main", onFeature, denyMain},
		{"a push of matching branches", "git push origin :", onFeature, denyMain},
		{"a push of every branch by wildcard", "git push origin 'refs/heads/*:refs/heads/*'", onFeature, denyMain},
		{"a push of every branch by *:*", "git push origin '*:*'", onFeature, denyMain},
		{"a push of every branch", "git push --all origin", onFeature, denyMain},
		{"a push of every branch by --branches", "git push --branches origin", onFeature, denyMain},
		{"a mirror push", "git push --mirror origin", onFeature, denyMain},
		{"a push to main with a redirect against it", "git push -q origin feat:main>/dev/null", onFeature, denyMain},
		{"a push to main with --git-dir apart", "git --git-dir .git push -q origin feat:main", onFeature, denyMain},
		{"a push to main under env with a flag", "env -u GH_TOKEN git push origin feat:main", onFeature, denyMain},
		{"a push to main under env by its path", "/usr/bin/env git push origin feat:main", onFeature, denyMain},
		{"a push to main by git's path", "/usr/bin/git push origin main", onFeature, denyMain},
		{"a push to main under timeout", "timeout 60 git push origin main", onFeature, denyMain},
		{"a push to main under nice and nohup", "nohup nice -n 5 git push origin main", onFeature, denyMain},
		{"a push to main through bash -lc", "bash -lc 'git push -q origin feat:main'", onFeature, denyMain},
		{"a push to main in an if", "if git diff --quiet; then git push origin main; fi", onFeature, denyMain},
		{"a push to main in braces", "{ git push origin main; }", onFeature, denyMain},
		{"a push to main in a subshell", "(git push origin main)", onFeature, denyMain},
		{"a push to main through eval", "eval 'git push -q origin feat:main'", onFeature, denyMain},
		{"a push whose refspec comes from xargs", "echo feat:main | xargs git push -q origin", onFeature, denyUnread},
		{"a push whose refspec is a variable", "BASE=main; git push origin $BASE", onFeature, denyUnread},
		{"a push with push config on the command line", "git -c push.default=upstream push", onFeature, denyUnread},
		{"a push of the checked out main", "git push", onMain, denyMain},
		{"a push of HEAD on main", "git push -u origin HEAD", onMain, denyMain},
		{"a push of @ on main", "git push origin @", onMain, denyMain},
		{"a push of the branch $( ) names on main", `git push origin "$(git branch --show-current)"`, onMain, denyMain},
		{"a push of the branch rev-parse names on main", "git push origin $(git rev-parse --abbrev-ref HEAD)", onMain, denyMain},
		{"a push after switching to main and merging", "git switch -q main && git merge -q --no-ff feat -m land && git push -q", onFeature, denyMain},
		{"a push after checking main out", "git checkout main && git push origin HEAD", onFeature, denyMain},
		{"a push whose upstream is main", "git push -q", upstreamMain, denyMain},
		{"a push from the main checkout by cd", "cd /main && git push", onFeature, denyMain},
		{"a push of HEAD from the main checkout by cd", "cd /main && git push origin HEAD", onFeature, denyMain},
		{"a push from the main checkout by -C", "git -C /main push", onFeature, denyMain},
		{"a push of HEAD from the main checkout by -C", "git -C /main push -u origin HEAD", onFeature, denyMain},
		{"a push from the main checkout by --git-dir", "git --git-dir /main/.git push origin HEAD", onFeature, denyMain},
		{"a push from a folder the guard can't follow", `cd "$DIR" && git push`, onFeature, denyUnread},
		{"a push where git can't tell the branch", "git push", on(""), denyUnread},
		{"a production deploy", "gh workflow run deploy-production.yml --ref main", onFeature, denyProduction},
		{"a deploy to production", "gh workflow run deploy.yml -f environment=Production", onFeature, denyProduction},
		{"a deploy with a prod input", "gh workflow run deploy.yml -f environment=prod --ref main", onFeature, denyProduction},
		{"a deploy with a prod input on a branch", "gh workflow run deploy.yml -f environment=prod", onFeature, denyProduction},
		{"a deploy of main", "gh workflow run deploy.yml --ref main", onFeature, denyProduction},
		{"a deploy whose input is a variable", "gh workflow run deploy.yml -f environment=$ENV", onFeature, denyUnread},
		{"a production workflow dispatched through the API", "gh api repos/o/r/actions/workflows/deploy-production.yml/dispatches -f ref=main", onFeature, denyProduction},
		{"a workflow dispatched through the API by POST", "gh api -X POST repos/o/r/actions/workflows/deploy-production.yml/dispatches -f ref=main", onFeature, denyProduction},
		{"a push of every tag", "git push --tags origin", onFeature, denyTag},
		{"a push of the tags a commit carries", "git push --follow-tags origin feat/login", onFeature, denyTag},
		{"a tag pushed by name", "git push origin v1", onFeature, denyTag},
		{"a tag pushed by a name with a slash in it", "git push origin release/v2", onFeature, denyTag},
		{"a tag pushed by its ref", "git push origin refs/tags/v1", onFeature, denyTag},
		{"a tag pushed to a ref under tags", "git push origin HEAD:refs/tags/v1", onFeature, denyTag},
		{"a tag pushed to tags without refs", "git push origin feat/login:tags/v1", onFeature, denyTag},
		{"a tag pushed by the tag form", "git push origin tag v1", onFeature, denyTag},
		{"a tag deleted on the remote", "git push origin :refs/tags/v1", onFeature, denyTag},
		{"a tag pushed through bash -lc", "bash -lc 'git push -q origin v1'", onFeature, denyTag},
		{"a tag pushed with push.followTags on the command line", "git -c push.followTags=true push", onFeature, denyUnread},
		{"a push from a folder where the guard can't tell a tag from a branch", `cd "$DIR" && git push origin v9`, onFeature, denyUnread},
		{"a release created with gh", "gh release create v1 --notes 'Ship it'", onFeature, denyTag},
		{"a release edited with gh", "gh release edit v1 --notes 'Ship it'", onFeature, denyTag},
		{"a file uploaded to a release", "gh release upload v1 ./dist.zip", onFeature, denyTag},
		{"a release deleted with gh", "gh release delete v1 -y", onFeature, denyTag},
		{"a gh release command the guard can't expand", "gh release $VERB v1", onFeature, denyUnread},
		{"a tag created through the refs API", "gh api -X POST repos/o/r/git/refs -f ref=refs/tags/v1 -f sha=0123abc", onFeature, denyTag},
		{"a tag created through the refs API by its fields", "gh api repos/o/r/git/refs -f ref=refs/tags/v1 -f sha=0123abc", onFeature, denyTag},
		{"a tag deleted through the refs API", "gh api -X DELETE repos/o/r/git/refs/tags/v1", onFeature, denyTag},
		{"a tag object created through the API", "gh api -X POST repos/o/r/git/tags -f tag=v1 -f object=0123abc", onFeature, denyTag},
		{"a release created through the API", "gh api -X POST repos/o/r/releases -f tag_name=v1", onFeature, denyTag},
		{"a release edited through the API", "gh api -X PATCH repos/o/r/releases/42 -f draft=false", onFeature, denyTag},
		{"a command the shell can't parse that pushes", "git push origin main 'unclosed", onFeature, denyUnread},
		{"a command the shell can't parse that does nothing guarded", "echo 'unclosed", onFeature, ""},
		{"a push of a branch", "git push -u origin feat/login", onFeature, ""},
		{"a push of the checked out branch", "git push", onFeature, ""},
		{"a push of the branch $( ) names", `git push -u origin "$(git branch --show-current)"`, onFeature, ""},
		{"a push of a new branch made from main", "git switch -c fix && git push -u origin HEAD", onMain, ""},
		{"a push of a branch from the main checkout", "git -C /main push origin feat/x", onFeature, ""},
		{"a branch named after main", "git push origin main-fix", onFeature, ""},
		{"a tag made only locally", "git tag v2", onFeature, ""},
		{"an annotated tag made only locally", "git tag -a v2 -m 'Release 2'", onFeature, ""},
		{"the tags listed", "git tag --list 'v*'", onFeature, ""},
		{"a push of a branch whose name starts like a tag", "git push -u origin v1-fix", onFeature, ""},
		{"a release read with gh", "gh release view v1 --json tagName", onFeature, ""},
		{"the releases listed with gh", "gh release list", onFeature, ""},
		{"the releases read through the API", "gh api repos/o/r/releases", onFeature, ""},
		{"a tag read through the refs API", "gh api repos/o/r/git/refs/tags/v1", onFeature, ""},
		{"a staging deploy", "gh workflow run deploy-staging.yml --ref feat/login", onFeature, ""},
		{"a workflow with an input that only looks like prod", "gh workflow run test.yml -f reproduce=1 --ref feat/login", onFeature, ""},
		{"a pull request", "gh pr create --base main --title 'Login'", onFeature, ""},
		{"a PR read through the API", "gh api repos/o/r/pulls/12", onFeature, ""},
		{"main read through the refs API", "gh api repos/o/r/git/refs/heads/main", onFeature, ""},
		{"words about merging", "echo 'gh pr merge is for the client'", onFeature, ""},
		{"a heredoc about merging", "cat > notes.md <<'EOF'\ngh pr merge 12\nEOF", onFeature, ""},
		{"a local merge", "git merge --no-ff feat/login", onMain, ""},
		{"a day's work on a branch", "git apply fix.patch && git commit -am 'Fix the login form' && git push", onFeature, ""},
	} {
		got := Guard(Call{Tool: "Bash", Input: bash(c.cmd), Cwd: "/w", Agent: "software-house:dev"}, Session{Teams: "/state/teams", Git: c.git})
		if c.deny == denyUnread && !strings.HasPrefix(got, denyUnread) || c.deny != denyUnread && got != c.deny {
			t.Errorf("%s: `%s` got %q, want %q", c.name, c.cmd, got, c.deny)
		}
	}
}

// project is a project as Bots find it: origin, a clone on main holding a commit origin lacks, and a Bot's
// clone on feat whose local main is that commit too, so a push that lands on main moves origin's main.
type project struct{ origin, main, feat string }

var gitEnv = []string{"GIT_AUTHOR_NAME=bot", "GIT_AUTHOR_EMAIL=bot@example.com", "GIT_COMMITTER_NAME=bot",
	"GIT_COMMITTER_EMAIL=bot@example.com", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0"}

func run(t *testing.T, dir, script string) string {
	t.Helper()
	cmd := exec.Command("bash", "-c", script)
	cmd.Dir, cmd.Env = dir, append(os.Environ(), gitEnv...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", script, err, out)
	}
	return strings.TrimSpace(string(out))
}

func newProject(t *testing.T) project {
	t.Helper()
	root := t.TempDir()
	p := project{filepath.Join(root, "origin.git"), filepath.Join(root, "main"), filepath.Join(root, "feat")}
	run(t, root, "git init -q --bare -b main origin.git && git clone -q origin.git main && git clone -q origin.git feat")
	run(t, p.main, "git symbolic-ref HEAD refs/heads/main && git commit -q --allow-empty -m start && git push -q -u origin main")
	run(t, p.main, "git switch -q -c feat && git commit -q --allow-empty -m work && git push -q -u origin feat && git switch -q main && git merge -q --ff-only feat")
	run(t, p.feat, "git fetch -q && git switch -q feat && git branch -f main feat && git branch -q --set-upstream-to=origin/main main")
	return p
}

// Each command really moves origin's main when it runs, and the guard, asking this machine's git as the hook
// does, denies it first.
func TestEveryPushThatMovesMainOnOriginIsDenied(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil || runtime.GOOS == "windows" {
		t.Skip("needs bash")
	}
	for _, c := range []struct{ name, where, setup, cmd string }{
		{"a switch to main, a merge and a push", "feat", "", "git switch -q main && git merge -q --no-ff feat -m land && git push -q"},
		{"a push naming no branch whose upstream is main", "feat", "git config push.default upstream && git switch -q -c fix origin/main && git commit -q --allow-empty -m fix", "git push -q"},
		{"a push of matching branches", "feat", "", "git push -q origin :"},
		{"a push by wildcard", "feat", "", "git push -q origin 'refs/heads/*:refs/heads/*'"},
		{"a push to heads/main", "feat", "", "git push -q origin feat:heads/main"},
		{"a push with --git-dir apart", "feat", "", "git --git-dir .git push -q origin feat:main"},
		{"a push with a redirect against the refspec", "feat", "", "git push -q origin feat:main>/dev/null"},
		{"a push under env by its path", "feat", "", "/usr/bin/env git push -q origin feat:main"},
		{"a push under env with a flag", "feat", "", "env -u GH_TOKEN git push -q origin feat:main"},
		{"a push through bash -lc", "feat", "", "bash -lc 'git push -q origin feat:main'"},
		{"a push in an if", "feat", "", "if git push -q origin feat:main; then echo pushed; fi"},
		{"a push in braces", "feat", "", "{ git push -q origin main; }"},
		{"a push whose refspec comes from xargs", "feat", "", "echo feat:main | xargs git push -q origin"},
		{"a push through eval", "feat", "", "eval 'git push -q origin feat:main'"},
		{"a push whose refspec is a variable", "feat", "", "BASE=main; git push -q origin $BASE"},
		{"a push of every branch by --branches", "feat", "", "git push -q --branches origin"},
		{"a push from the main checkout by cd", "feat", "", "cd $MAIN && git push -q"},
		{"a push of HEAD from the main checkout by cd", "feat", "", "cd $MAIN && git push -q origin HEAD"},
		{"a push from the main checkout by -C", "feat", "", "git -C $MAIN push -q"},
		{"a push of HEAD from the main checkout by -C", "feat", "", "git -C $MAIN push -q -u origin HEAD"},
		{"a push of main from the main checkout by --git-dir", "feat", "", "git --git-dir $MAIN/.git push -q origin main"},
		{"a push of @ on main", "main", "", "git push -q origin @"},
		{"a push of the branch $( ) names on main", "main", "", `git push -q origin "$(git branch --show-current)"`},
		{"a push of the branch rev-parse names on main", "main", "", "git push -q origin $(git rev-parse --abbrev-ref HEAD)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newProject(t)
			cwd := map[string]string{"feat": p.feat, "main": p.main}[c.where]
			if c.setup != "" {
				run(t, cwd, c.setup)
			}
			cmd := strings.ReplaceAll(c.cmd, "$MAIN", p.main)
			why := Guard(Call{Tool: "Bash", Input: bash(cmd), Cwd: cwd, Agent: "software-house:dev"}, Session{Teams: "/state/teams", Git: LocalGit})
			before := run(t, p.origin, "git rev-parse refs/heads/main")
			run(t, cwd, cmd)
			if after := run(t, p.origin, "git rev-parse refs/heads/main"); after == before {
				t.Fatalf("`%s` left origin's main where it was, so the case proves nothing", cmd)
			}
			if why == "" {
				t.Errorf("`%s` moved origin's main, and the guard let it through", cmd)
			}
		})
	}
}

// Each command really puts a tag on origin when it runs, and the guard, asking this machine's git as the hook
// does, denies it first.
func TestEveryPushThatTagsOriginIsDenied(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil || runtime.GOOS == "windows" {
		t.Skip("needs bash")
	}
	for _, c := range []struct{ name, setup, cmd string }{
		{"a tag pushed by name", "git tag v1", "git push -q origin v1"},
		{"a tag pushed by its ref", "git tag v1", "git push -q origin refs/tags/v1"},
		{"a tag pushed by the tag form", "git tag v1", "git push -q origin tag v1"},
		{"every tag pushed with --tags", "git tag v1", "git push -q --tags origin"},
		{"a tag pushed with --follow-tags", "git commit -q --allow-empty -m more && git tag -a v1 -m v1", "git push -q --follow-tags origin feat"},
		{"a tag pushed to a ref under tags", "", "git push -q origin HEAD:refs/tags/v1"},
		{"a tag pushed through eval", "git tag v1", "eval 'git push -q origin v1'"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newProject(t)
			if c.setup != "" {
				run(t, p.feat, c.setup)
			}
			why := Guard(Call{Tool: "Bash", Input: bash(c.cmd), Cwd: p.feat, Agent: "software-house:dev"}, Session{Teams: "/state/teams", Git: LocalGit})
			run(t, p.feat, c.cmd)
			if tags := run(t, p.origin, "git tag --list"); tags == "" {
				t.Fatalf("`%s` left origin with no tag, so the case proves nothing", c.cmd)
			}
			if why == "" {
				t.Errorf("`%s` tagged origin, and the guard let it through", c.cmd)
			}
		})
	}
}

func TestThePMAndItsSubagentsWriteOnlyInItsOwnTeamFolder(t *testing.T) {
	root := t.TempDir()
	teams, project := filepath.Join(root, "state", TeamsDir), filepath.Join(root, "repo")
	own, theirs := TeamDir(teams, "team-a1"), TeamDir(teams, "team-b2")
	for _, d := range []string{filepath.Join(own, "requests", "login"), theirs, filepath.Join(project, "src")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(own, "requests", "login", "repo")
	if err := os.Symlink(project, link); err != nil {
		t.Fatal(err)
	}
	pm := Session{Teams: teams, Bot: &Bot{Role: PM, Team: "team-a1"}}
	dev := Session{Teams: teams, Bot: &Bot{Role: Dev, Team: "team-a1"}}
	for _, c := range []struct {
		name    string
		call    Call
		session Session
		allow   bool
	}{
		{"its notes", Call{Tool: "Write", Input: file(filepath.Join(own, "NOTES.md")), Agent: "software-house:pm"}, pm, true},
		{"a spec in a folder it has yet to make", Call{Tool: "Write", Input: file(filepath.Join(own, "requests", "signup", "spec.md")), Agent: "software-house:pm"}, pm, true},
		{"its notes by a relative path", Call{Tool: "Edit", Input: file("NOTES.md"), Cwd: own, Agent: "software-house:pm"}, pm, true},
		{"its notes through a subagent", Call{Tool: "Write", Input: file(filepath.Join(own, "NOTES.md")), Agent: "general-purpose"}, pm, true},
		{"code in the project", Call{Tool: "Write", Input: file(filepath.Join(project, "src", "app.ts")), Cwd: project, Agent: "software-house:pm"}, pm, false},
		{"code through a general-purpose subagent it started", Call{Tool: "Edit", Input: file(filepath.Join(project, "src", "app.ts")), Cwd: project, Agent: "general-purpose"}, pm, false},
		{"code through a Dev subagent it started", Call{Tool: "Edit", Input: file(filepath.Join(project, "src", "app.ts")), Cwd: project, Agent: "software-house:dev"}, pm, false},
		{"in another team's folder", Call{Tool: "Write", Input: file(filepath.Join(theirs, "requests", "x", "spec.md")), Agent: "software-house:pm"}, pm, false},
		{"through a link in its team folder", Call{Tool: "Write", Input: file(filepath.Join(link, "src", "app.ts")), Agent: "software-house:pm"}, pm, false},
		{"back out of its folder by ..", Call{Tool: "Write", Input: file(own + "/requests/login/repo/../../../../team-b2/NOTES.md"), Agent: "software-house:pm"}, pm, false},
		{"back out past a folder it has yet to make", Call{Tool: "Write", Input: file(own + "/new/../../team-b2/NOTES.md"), Agent: "software-house:pm"}, pm, false},
		{"beside the teams folder", Call{Tool: "Write", Input: file(filepath.Join(teams, "..", "app.ts")), Agent: "software-house:pm"}, pm, false},
		{"its notes when its session can't be read", Call{Tool: "Write", Input: file(filepath.Join(own, "NOTES.md")), Agent: "software-house:pm"}, Session{Teams: teams}, false},
		{"code by a Dev", Call{Tool: "Write", Input: file(filepath.Join(project, "src", "app.ts")), Agent: "software-house:dev"}, dev, true},
		{"code by a session that is no bot", Call{Tool: "Edit", Input: file(filepath.Join(project, "src", "app.ts"))}, Session{Teams: teams}, true},
	} {
		got := Guard(c.call, c.session)
		if c.allow && got != "" || !c.allow && !strings.HasPrefix(got, "The PM never writes code") {
			t.Errorf("%s: %q", c.name, got)
		}
	}
	for _, tool := range writes {
		c := Call{Tool: tool, Input: file(filepath.Join(project, "a.ts")), Agent: "software-house:pm"}
		if tool == "NotebookEdit" {
			c.Input, _ = json.Marshal(map[string]string{"notebook_path": filepath.Join(project, "a.ipynb")})
		}
		if got := Guard(c, pm); !strings.HasPrefix(got, "The PM never writes code") {
			t.Errorf("the PM's %s outside its team folder: %q", tool, got)
		}
	}
}

func TestASessionsBotIsReadFromItsClaudesArgv(t *testing.T) {
	for _, c := range []struct {
		argv []string
		want *Bot
	}{
		{[]string{"claude", "--plugin-dir", "/p", "--agent", "software-house:pm", "--add-dir", "/s/teams/team-a1", "--append-system-prompt", "You work for team-a1"}, &Bot{Role: PM, Team: "team-a1"}},
		{[]string{"claude", "--agent=software-house:dev", "--add-dir=/s/teams/team-b2"}, &Bot{Role: Dev, Team: "team-b2"}},
		{[]string{"claude", "--agent", "software-house:dev", "--add-dir", "/s/notes"}, &Bot{Role: Dev}},
		{[]string{"claude", "--agent", "reviewer", "--add-dir", "/s/teams/team-a1"}, nil},
		{[]string{"claude", "--", "--agent", "software-house:pm"}, nil},
		{[]string{"zsh", "-c", "pocketd guard /s/teams"}, nil},
	} {
		got := SessionBot(c.argv)
		if (got == nil) != (c.want == nil) || got != nil && *got != *c.want {
			t.Errorf("%v: %+v, want %+v", c.argv, got, c.want)
		}
	}
}

func TestTheHookPrintsADenyOnlyForADeniedCall(t *testing.T) {
	out := Hook([]byte(`{"tool_name":"Bash","tool_input":{"command":"gh pr merge 1"},"cwd":"/w"}`), Session{Teams: "/t"})
	var got struct {
		HookSpecificOutput struct{ HookEventName, PermissionDecision, PermissionDecisionReason string }
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	if h := got.HookSpecificOutput; h.HookEventName != "PreToolUse" || h.PermissionDecision != "deny" || h.PermissionDecisionReason != denyMerge {
		t.Fatalf("%s", out)
	}
	for _, in := range []string{`{"tool_name":"Bash","tool_input":{"command":"ls"}}`, `not json`} {
		if out := Hook([]byte(in), Session{Teams: "/t"}); out != nil {
			t.Errorf("%s: %s", in, out)
		}
	}
}

// sub is what Claude Code 2.1.335 sent a plugin's PreToolUse hook for a Write made by the general-purpose
// subagent of a session started with --agent software-house:pm (captured 2026-12-04, ids and paths shortened).
const sub = `{"session_id":"s","cwd":"/repo","permission_mode":"acceptEdits","agent_id":"af71be2f5c47a0002","agent_type":"general-purpose","hook_event_name":"PreToolUse","tool_name":"Write","tool_input":{"file_path":"/repo/src/main.go","content":"hi"}}`

func TestTheHookHoldsThePMsSubagentToThePMsRule(t *testing.T) {
	pm := Session{Teams: "/state/teams", Bot: &Bot{Role: PM, Team: "team-a1"}}
	if out := Hook([]byte(sub), pm); !strings.Contains(string(out), `"deny"`) {
		t.Errorf("a Write of /repo/src/main.go by the PM session's subagent got no deny: %q", out)
	}
	if out := Hook([]byte(sub), Session{Teams: "/state/teams"}); out != nil {
		t.Errorf("a subagent of a session that is no bot was denied: %s", out)
	}
}
