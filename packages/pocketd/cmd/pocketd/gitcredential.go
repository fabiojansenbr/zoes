package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"

	"pocketd/internal/ops"
)

// gitCredential is git's credential helper in a Bot session that acts as the bots' GitHub App: `pocketd
// git-credential get` asks the running pocketd for a token for the repository git names.
func gitCredential(sock, action string, in io.Reader, out, errOut io.Writer) error {
	return credential(action, in, out, errOut, func(repo string) (string, error) {
		c, err := ops.Dial(sock)
		if err != nil {
			return "", err
		}
		defer c.Close()
		if err := c.Send(ops.Msg{Op: "github-token", Text: repo}); err != nil {
			return "", err
		}
		m, err := c.Recv()
		if err != nil {
			return "", err
		}
		if m.Ev != "github-token" {
			return "", errors.New(m.Error)
		}
		return m.Text, nil
	})
}

// credential speaks git's credential protocol for action. Only get answers: store and erase have nothing to
// keep, since pocketd mints every token. A get names github.com over https and the repository's path, which
// git sends with credential.useHttpPath. A refusal goes to errOut and fails, because git shows a helper's
// stderr: without it the bot sees only git's own "could not read Username" and has to guess why.
func credential(action string, in io.Reader, out, errOut io.Writer, token func(repo string) (string, error)) error {
	attrs := map[string]string{}
	sc := bufio.NewScanner(in)
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), "=")
		if !ok {
			break
		}
		attrs[k] = v
	}
	if action != "get" || attrs["protocol"] != "https" || attrs["host"] != "github.com" {
		return nil
	}
	parts := strings.Split(strings.TrimSuffix(strings.Trim(attrs["path"], "/"), ".git"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil
	}
	tok, err := token(parts[0] + "/" + parts[1])
	if err != nil {
		fmt.Fprintln(errOut, "pocketd git-credential: "+err.Error())
		return err
	}
	if tok == "" {
		return nil
	}
	_, err = fmt.Fprintf(out, "username=x-access-token\npassword=%s\n", tok)
	return err
}
