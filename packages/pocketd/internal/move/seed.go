package move

import (
	"fmt"
	"strings"

	"pocketd/internal/ops"
)

// CopiedRefs holds the branches Seed brought, as src has them, so the commits src has don't count as work only dst has.
const CopiedRefs = "refs/zoes/copied"

// ClonedTags holds the tags dst's clone came with, whose commits may be on no branch of the remote.
const ClonedTags = "refs/zoes/tags"

// tagsNoted is set once ClonedTags holds them: a tag made after that is a session's.
const tagsNoted = "zoes.tagsnoted"

// Seed puts project on dst in ~/code, from its remote where dst can read it and from src where it can't, with base to
// start from, the commits of branch that only src has, the name commits there carry, and the files a move copies. It
// answers with the folder. Other sessions may be working in the same clone: their branches and commits stay as they are.
func Seed(src *Host, project string, dst *Host, base, branch, id string) (string, error) {
	origin, _ := src.origin(project)
	into, err := claim(dst, project)
	if err != nil {
		return "", err
	}
	has, _ := dst.origin(into)
	same := SameOrigin(has, origin)
	noted, _ := dst.git(into, nil, "config", "--get", tagsNoted)
	// A folder a copy finished in is this project's even once its remote has moved.
	if cloned(dst, into) && (same || noted != "") {
		if url := httpsURL(origin); url != "" && !same {
			if err := pointAt(dst, into, url); err != nil {
				return "", err
			}
		}
		// Best effort: what src has pushed since the clone then needs no sending.
		_, _ = dst.op(ops.Msg{Op: "exec", Cwd: into, Env: []string{"GIT_TERMINAL_PROMPT=0", "GIT_SSH_COMMAND=ssh -o BatchMode=yes"}, Argv: []string{"git", "fetch", "-q", "origin"}, TimeoutMs: 600000})
	} else {
		if base == "" {
			head, err := src.git(project, nil, "symbolic-ref", "-q", "--short", "HEAD")
			if err != nil {
				return "", err
			}
			base = head
		}
		if _, err := CloneProject(src, project, dst, origin, into, base, id, false); err != nil {
			return "", err
		}
	}
	if noted == "" {
		if _, err := dst.git(into, nil, "fetch", "-q", "--no-tags", ".", "+refs/tags/*:"+ClonedTags+"/*"); err != nil {
			return "", err
		}
		if _, err := dst.git(into, nil, "config", tagsNoted, "true"); err != nil {
			return "", err
		}
	}
	// git moves no branch that is checked out.
	if _, err := dst.git(into, nil, "checkout", "-q", "--detach"); err != nil {
		return "", err
	}
	for _, b := range []string{base, branch} {
		if err := sendBranch(src, project, dst, into, b, id); err != nil {
			return "", err
		}
	}
	if _, err := dst.git(into, nil, "rev-parse", "-q", "--verify", "refs/heads/"+base); err != nil {
		// A clone has only its default branch, and a new worktree starts from a branch of its own. With no base on the
		// remote either, the launch says so.
		_, _ = dst.git(into, nil, "branch", "-q", "--no-track", "--", base, "refs/remotes/origin/"+base)
	}
	for _, key := range []string{"user.name", "user.email"} {
		if v := src.GitConfig(project, key); v != "" {
			if _, err := dst.git(into, nil, "config", key, v); err != nil {
				return "", err
			}
		}
	}
	_, err = CopyFiles(src, project, dst, into)
	return into, err
}

// claim is project's folder on dst, noted before anything is in it: another project there may have the same name, and
// may have no remote to tell them apart by.
func claim(dst *Host, project string) (string, error) {
	code := dst.Home + "/code"
	if err := dst.mkdir(code); err != nil {
		return "", err
	}
	for n := 1; ; n++ {
		name := baseName(project)
		if n > 1 {
			name = fmt.Sprintf("%s-%d", name, n)
		}
		note := code + "/." + name + ".from"
		if !exists(dst, note) {
			return code + "/" + name, dst.write(note, []byte(project))
		}
		from, err := dst.read(note)
		if err != nil {
			return "", err
		}
		if string(from) == project {
			return code + "/" + name, nil
		}
	}
}

// cloned is whether a clone finished before; one cut short has no commit to be at.
func cloned(dst *Host, into string) bool {
	_, err := dst.git(into, nil, "rev-parse", "-q", "--verify", "HEAD^{commit}")
	return err == nil
}

// sendBranch brings a branch of project to dst, unless dst has all of it. It fails rather than move the branch away from
// commits only dst has, or under a session that has it open.
func sendBranch(src *Host, project string, dst *Host, into, branch, id string) error {
	if branch == "" {
		return nil
	}
	ref, copied := "refs/heads/"+branch, CopiedRefs+"/"+branch
	tip, err := src.git(project, nil, "rev-parse", "-q", "--verify", ref+"^{commit}")
	if err != nil {
		// Not a branch here.
		return nil
	}
	_, err = dst.git(into, nil, "merge-base", "--is-ancestor", tip, "refs/remotes/origin/"+branch)
	pushed := err == nil
	if at, err := dst.git(into, nil, "for-each-ref", "--format=%(objectname) %(worktreepath)", ref); err != nil {
		return err
	} else if at == "" && pushed {
		return nil
	} else if at != "" {
		if _, err := dst.git(into, nil, "merge-base", "--is-ancestor", tip, ref); err == nil {
			if pushed {
				return nil
			}
			_, err = dst.git(into, nil, "update-ref", copied, tip)
			return err
		}
		theirs, err := dst.git(into, nil, "rev-list", "--count", ref, "--not", "--remotes", "--glob="+CopiedRefs)
		if err != nil {
			return err
		}
		if _, open, _ := strings.Cut(at, " "); theirs != "0" || open != "" {
			if pushed {
				return nil
			}
			return fmt.Errorf("Another session on this sandbox uses %[1]s, without your latest commits. Push %[1]s, then try again.", branch)
		}
	}
	if pushed {
		// What was copied before stays noted: a session may have begun on it.
	} else if _, err := dst.git(into, nil, "cat-file", "-e", tip+"^{commit}"); err != nil {
		if err := sendCommits(src, project, dst, into, ref, copied, id); err != nil {
			return err
		}
	} else if _, err := dst.git(into, nil, "update-ref", copied, tip); err != nil {
		return err
	}
	_, err = dst.git(into, nil, "update-ref", ref, tip)
	return err
}

// sendCommits brings what dst lacks of src's ref to dst, as its ref to.
func sendCommits(src *Host, project string, dst *Host, into, ref, to, id string) error {
	heads, err := dst.git(into, nil, "for-each-ref", "--format=%(objectname)", "refs/heads", CopiedRefs)
	if err != nil {
		return err
	}
	has := strings.Fields(heads)
	if _, err := dst.git(into, nil, "rev-parse", "-q", "--verify", "refs/remotes/origin/HEAD"); err == nil {
		// src may not have fetched what dst cloned, so what both have is where the branch left origin.
		edge, err := src.git(project, nil, "rev-list", "--boundary", ref, "--not", "--remotes=origin")
		if err != nil {
			return err
		}
		for _, line := range strings.Fields(edge) {
			oid, ok := strings.CutPrefix(line, "-")
			if !ok {
				continue
			}
			if _, err := dst.git(into, nil, "cat-file", "-e", oid+"^{commit}"); err == nil {
				has = append(has, oid)
			}
		}
	}
	dir := src.Shared + "/move"
	if err := src.mkdir(dir); err != nil {
		return err
	}
	file := dir + "/" + id + ".branch.pack"
	defer src.remove(file)
	if _, err := src.git(project, nil, append([]string{"bundle", "create", "-q", file, "--ignore-missing", ref, "--not"}, has...)...); err != nil {
		return err
	}
	data, err := src.read(file)
	if err != nil {
		return err
	}
	sent, err := Send(dst, Pack{Bundle: data}, id)
	if err != nil {
		return err
	}
	defer dst.remove(sent)
	_, err = dst.git(into, nil, "fetch", "-q", sent, "+"+ref+":"+to)
	return err
}

// GitConfig is a value of project's git config, "" when it has none.
func (h *Host) GitConfig(project, key string) string {
	value, _ := h.run(project, nil, "git", "config", "--get", key)
	return value
}
