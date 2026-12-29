//go:build unix

package e2e

import (
	"os"
	"path/filepath"
	"testing"

	"pocketd/internal/accounts"
	"pocketd/internal/ops"
)

func (h *Harness) claudeAccount(op string) accounts.Account {
	h.t.Helper()
	c := h.Ops()
	c.Send(ops.Msg{Op: op})
	r, err := c.Recv()
	if err != nil || r.Ev != "accounts" {
		h.t.Fatalf("%+v %v", r, err)
	}
	for _, a := range r.Accounts {
		if a.Provider == "claude" && a.ID == accounts.BuiltIn {
			return a
		}
	}
	h.t.Fatalf("no Claude row in %+v", r.Accounts)
	return accounts.Account{}
}

func TestASandboxsClaudeAccountShowsTheUsageItsTurnReports(t *testing.T) {
	h, phone, _, id := chatClaude(t)
	if err := os.WriteFile(filepath.Join(h.Home, "claude.token"), []byte("tok"), 0o600); err != nil {
		t.Fatal(err)
	}
	if a := h.claudeAccount("accounts.usage"); !a.SignedIn || a.Usage != nil {
		t.Fatalf("before a turn: %+v", a)
	}
	phone.Prompt(id, "report-usage")
	phone.WaitAll("the turn", streamOf(id, "assistant", "echo: report-usage"))
	h.eventually("the reported usage", func() bool { return h.claudeAccount("accounts").Usage != nil })
	u := h.claudeAccount("accounts.usage").Usage
	if u == nil || u.Stale || u.Session == nil || u.Week == nil || u.Session.Percent != 41 || u.Week.Percent != 16 || u.Session.ResetsAt < u.At {
		t.Fatalf("%+v", u)
	}
}
