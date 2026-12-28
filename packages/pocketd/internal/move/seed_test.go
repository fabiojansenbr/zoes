package move

import (
	"crypto/rand"
	"testing"

	"pocketd/internal/ops"
)

func TestSeedingAMachineBringsTheBaseTheUnpushedBranchAndTheSecretsOnce(t *testing.T) {
	src, from, _, _ := repos(t)
	dst := testHost(t, t.TempDir())
	git(t, from, "config", "user.email", "ada@example.com")
	write(t, from+"/.env", "KEY=1")
	tree, err := Seed(src, from, dst, "main", "feat", "s1")
	if err != nil {
		t.Fatal(err)
	}
	if tree != dst.Home+"/code/app" || git(t, tree, "rev-parse", "refs/heads/feat") != git(t, from, "rev-parse", "feat") {
		t.Fatalf("seeded %s without the branch", tree)
	}
	if git(t, tree, "rev-parse", "HEAD") != git(t, from, "rev-parse", "main") {
		t.Fatal("not at the base")
	}
	if !exists(dst, tree+"/.env") {
		t.Fatal(".env stayed behind")
	}
	if again, err := Seed(src, from, dst, "main", "feat", "s1"); err != nil || again != tree {
		t.Fatalf("again: %s, %v", again, err)
	}
	if src.GitConfig(from, "user.email") != "ada@example.com" || src.GitConfig(from, "zoes.none") != "" {
		t.Fatal("wrong git config")
	}
}

func TestSeedingBringsABaseThatIsNotTheRemotesDefaultAndItsUnpushedCommits(t *testing.T) {
	src, from, dst, into := repos(t)
	git(t, from, "checkout", "-q", "main")
	git(t, from, "branch", "develop", "feat")
	git(t, from, "push", "-q", "origin", "develop")
	at := func(tree, ref string) string { return git(t, tree, "rev-parse", ref) }
	if _, err := Seed(src, from, dst, "develop", "", "s1"); err != nil || at(into, "refs/heads/develop") != at(from, "develop") {
		t.Fatalf("pushed base: %v", err)
	}
	write(t, from+"/a.txt", "three\n")
	git(t, from, "commit", "-qam", "three")
	if _, err := Seed(src, from, dst, "main", "", "s1"); err != nil || at(into, "refs/heads/main") != at(from, "main") {
		t.Fatalf("base with an unpushed commit: %v", err)
	}
	git(t, from, "branch", "-qD", "develop")
	git(t, into, "branch", "-qD", "develop")
	git(t, into, "fetch", "-q")
	if _, err := Seed(src, from, dst, "develop", "", "s1"); err != nil || at(into, "refs/heads/develop") != at(from, "origin/develop") {
		t.Fatalf("base only the remote has: %v", err)
	}
}

func TestSeedingAMachineWhoseNewRepositoriesStartOnTheBase(t *testing.T) {
	src, from, _, _ := repos(t)
	git(t, from, "remote", "remove", "origin")
	dst := testHost(t, t.TempDir())
	write(t, dst.Home+"/.gitconfig", "[init]\n\tdefaultBranch = main\n")
	tree, err := Seed(src, from, dst, "main", "", "s1")
	if err != nil || git(t, tree, "rev-parse", "HEAD") != git(t, from, "rev-parse", "main") {
		t.Fatalf("seeded %s: %v", tree, err)
	}
}

func TestSeedingSendsABranchOnlyAForkHas(t *testing.T) {
	src, from, dst, into := repos(t)
	fork := t.TempDir()
	git(t, fork, "init", "--bare", "-q")
	git(t, from, "remote", "add", "fork", fork)
	git(t, from, "push", "-q", "fork", "feat")
	if _, err := Seed(src, from, dst, "main", "feat", "s1"); err != nil || git(t, into, "rev-parse", "refs/heads/feat") != git(t, from, "rev-parse", "feat") {
		t.Fatalf("pushed to a fork: %v", err)
	}
	git(t, into, "branch", "-qD", "feat")
	write(t, from+"/a.txt", "three\n")
	git(t, from, "commit", "-qam", "three")
	if _, err := Seed(src, from, dst, "main", "feat", "s1"); err != nil || git(t, into, "rev-parse", "refs/heads/feat") != git(t, from, "rev-parse", "feat") {
		t.Fatalf("with a commit on top: %v", err)
	}
}

func TestSeedingAMachineThatClonedNewerCommitsSendsOnlyTheUnpushedOnes(t *testing.T) {
	src, from, dst, into := repos(t)
	git(t, from, "checkout", "-q", "main")
	big := make([]byte, 1<<20)
	rand.Read(big)
	write(t, from+"/big.bin", string(big))
	git(t, from, "add", ".")
	git(t, from, "commit", "-qm", "big")
	git(t, from, "push", "-q")
	git(t, from, "checkout", "-qb", "late")
	write(t, from+"/a.txt", "late\n")
	git(t, from, "commit", "-qam", "late")
	git(t, into, "pull", "-q")
	write(t, into+"/b.txt", "theirs\n")
	git(t, into, "add", ".")
	git(t, into, "commit", "-qm", "theirs")
	git(t, into, "push", "-q")
	sent, call := 0, dst.Call
	dst.Call = func(m ops.Msg) (ops.Msg, error) {
		sent += len(m.Data)
		return call(m)
	}
	if _, err := Seed(src, from, dst, "main", "late", "s1"); err != nil || git(t, into, "rev-parse", "refs/heads/late") != git(t, from, "rev-parse", "late") {
		t.Fatalf("seeded: %v", err)
	}
	if sent == 0 || sent > 1<<16 {
		t.Fatalf("sent %d bytes", sent)
	}
}

// joined is a machine a session already works on: feat, copied from src, is checked out in a worktree with a commit of
// its own on top.
func joined(t *testing.T) (src *Host, from string, dst *Host, into, theirs string) {
	src, from, dst, into = repos(t)
	if _, err := Seed(src, from, dst, "main", "feat", "s1"); err != nil {
		t.Fatal(err)
	}
	theirs = dst.Home + "/theirs"
	git(t, into, "worktree", "add", "-q", theirs, "feat")
	write(t, theirs+"/b.txt", "theirs\n")
	git(t, theirs, "add", ".")
	git(t, theirs, "commit", "-qm", "theirs")
	return src, from, dst, into, theirs
}

func onlyHere(t *testing.T, into string) string {
	return git(t, into, "rev-list", "--count", "--branches", "--not", "--remotes", "--glob="+CopiedRefs)
}

func TestSeedingForASecondSessionLeavesTheFirstOnesCommitsCountedAsItsOwn(t *testing.T) {
	src, from, dst, into, _ := joined(t)
	if n := onlyHere(t, into); n != "1" {
		t.Fatalf("%s commits only here before", n)
	}
	if _, err := Seed(src, from, dst, "main", "", "s2"); err != nil {
		t.Fatal(err)
	}
	if n := onlyHere(t, into); n != "1" {
		t.Fatalf("%s commits only here after", n)
	}
}

func TestSeedingNeverMovesABranchAnotherSessionHasOpen(t *testing.T) {
	src, from, dst, _, theirs := joined(t)
	head := git(t, theirs, "rev-parse", "HEAD")
	if _, err := Seed(src, from, dst, "main", "feat", "s2"); err != nil || git(t, theirs, "rev-parse", "HEAD") != head {
		t.Fatalf("a branch that has all of ours: %v", err)
	}
	write(t, from+"/a.txt", "three\n")
	git(t, from, "commit", "-qam", "three")
	if _, err := Seed(src, from, dst, "main", "feat", "s2"); err == nil || git(t, theirs, "rev-parse", "HEAD") != head || git(t, theirs, "status", "--porcelain") != "" {
		t.Fatalf("a branch without our last commit: %v", err)
	}
	git(t, from, "push", "-q", "origin", "HEAD")
	if _, err := Seed(src, from, dst, "main", "feat", "s2"); err != nil || git(t, theirs, "rev-parse", "HEAD") != head {
		t.Fatalf("once pushed: %v", err)
	}
}

func TestSeedingNeverDropsCommitsLeftOnABranchThatIsClosed(t *testing.T) {
	src, from, dst, into, theirs := joined(t)
	head := git(t, theirs, "rev-parse", "HEAD")
	git(t, into, "worktree", "remove", theirs)
	write(t, from+"/a.txt", "three\n")
	git(t, from, "commit", "-qam", "three")
	if _, err := Seed(src, from, dst, "main", "feat", "s2"); err == nil || git(t, into, "rev-parse", "refs/heads/feat") != head {
		t.Fatalf("moved off their commit: %v", err)
	}
}

func TestSeedingTakesABranchRewrittenSinceItWasCopied(t *testing.T) {
	src, from, dst, into := repos(t)
	if _, err := Seed(src, from, dst, "main", "feat", "s1"); err != nil {
		t.Fatal(err)
	}
	git(t, from, "commit", "-q", "--amend", "-m", "two again")
	if _, err := Seed(src, from, dst, "main", "feat", "s2"); err != nil || git(t, into, "rev-parse", "refs/heads/feat") != git(t, from, "rev-parse", "feat") {
		t.Fatalf("seeded: %v", err)
	}
	if n := onlyHere(t, into); n != "0" {
		t.Fatalf("%s copied commits count as only here", n)
	}
}

func TestSeedingMovesABaseRewrittenAndPushedSinceItWasCopied(t *testing.T) {
	src, from, dst, into := repos(t)
	git(t, from, "checkout", "-q", "main")
	write(t, from+"/m.txt", "one\n")
	git(t, from, "add", ".")
	git(t, from, "commit", "-qm", "base")
	if _, err := Seed(src, from, dst, "main", "", "s1"); err != nil {
		t.Fatal(err)
	}
	theirs := dst.Home + "/theirs"
	git(t, into, "worktree", "add", "-q", "-b", "theirs", theirs, "main")
	git(t, from, "commit", "-q", "--amend", "-m", "base again")
	git(t, from, "push", "-q", "origin", "main")
	if _, err := Seed(src, from, dst, "main", "", "s2"); err != nil || git(t, into, "rev-parse", "refs/heads/main") != git(t, from, "rev-parse", "main") {
		t.Fatalf("left on the old commit: %v", err)
	}
	if n := onlyHere(t, into); n != "0" {
		t.Fatalf("%s copied commits count as only here", n)
	}
}

func TestSeedingTwoProjectsOfOneNameKeepsThemApart(t *testing.T) {
	src, from, _, _ := repos(t)
	other, theirs, _, _ := repos(t)
	dst := testHost(t, t.TempDir())
	for _, p := range []string{from, theirs} {
		git(t, p, "remote", "remove", "origin")
	}
	write(t, theirs+"/a.txt", "another project\n")
	git(t, theirs, "commit", "-qam", "another")
	first, err := Seed(src, from, dst, "feat", "", "s1")
	if err != nil {
		t.Fatal(err)
	}
	second, err := Seed(other, theirs, dst, "feat", "", "s2")
	if err != nil || second != first+"-2" || git(t, second, "rev-parse", "feat") != git(t, theirs, "rev-parse", "feat") || git(t, first, "rev-parse", "feat") != git(t, from, "rev-parse", "feat") {
		t.Fatalf("%s, %s: %v", first, second, err)
	}
	if again, err := Seed(other, theirs, dst, "feat", "", "s3"); err != nil || again != second {
		t.Fatalf("again: %s, %v", again, err)
	}
}

func TestSeedingFollowsAProjectWhoseRemoteMoved(t *testing.T) {
	src, from, dst, into, theirs := joined(t)
	mine := git(t, theirs, "rev-parse", "HEAD")
	moved := t.TempDir()
	git(t, moved, "clone", "-q", "--bare", git(t, from, "remote", "get-url", "origin"), "moved.git")
	git(t, from, "remote", "set-url", "origin", moved+"/moved.git")
	if _, err := Seed(src, from, dst, "main", "", "s2"); err != nil {
		t.Fatal(err)
	}
	if git(t, into, "remote", "get-url", "origin") != moved+"/moved.git" || git(t, theirs, "rev-parse", "HEAD") != mine {
		t.Fatal("the clone stayed on the old remote, or another session's work moved")
	}
}

func TestSeedingLeavesARepositoryOfAnotherProjectAlone(t *testing.T) {
	src, from, _, _ := repos(t)
	dst := testHost(t, t.TempDir())
	into := dst.Home + "/code/app"
	git(t, dst.Home, "init", "-q", "code/app")
	git(t, into, "commit", "-q", "--allow-empty", "-m", "other")
	git(t, into, "remote", "add", "origin", "https://example.com/other.git")
	if _, err := Seed(src, from, dst, "main", "", "s1"); err == nil || git(t, into, "remote", "get-url", "origin") != "https://example.com/other.git" {
		t.Fatalf("took it over: %v", err)
	}
}

func TestACopyCutShortBeforeItsTagsWereNotedNotesThemNextTime(t *testing.T) {
	src, from, _, _ := repos(t)
	dst := testHost(t, t.TempDir())
	into, err := Seed(src, from, dst, "main", "", "s1")
	if err != nil {
		t.Fatal(err)
	}
	git(t, into, "config", "--unset", tagsNoted)
	git(t, into, "tag", "cloned")
	for _, tag := range []string{"cloned", "session"} {
		if _, err := Seed(src, from, dst, "main", "", "s1"); err != nil {
			t.Fatal(err)
		}
		git(t, into, "tag", "-f", "session")
		if got := git(t, into, "for-each-ref", "--format=%(refname:lstrip=3)", ClonedTags); got != "cloned" {
			t.Fatalf("noted %q before %s", got, tag)
		}
	}
}
