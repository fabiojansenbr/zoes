package wsserver

import (
	"errors"
	"path/filepath"
	"strings"

	"pocketd/internal/agent"
	"pocketd/internal/proto"
	"pocketd/internal/terminal"
)

// retitle names the Claude conversations in the Terminals that match after a
// rename, off the conn's loop, since it writes to their transcripts.
func (c *conn) retitle(match func(terminal.Info) bool, title string) {
	if c.s.Retitle != nil {
		go c.s.Retitle(match, title)
	}
}

// inside is whether path is dir or under it.
func inside(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// regenerate names a's session again from its latest conversation, then its
// Local or Worktree as a rename by the user would. The model call runs off
// the conn's loop.
func (c *conn) regenerate(a *agent.Agent, id string) error {
	if c.s.Launch == nil {
		return errors.New("Naming is off")
	}
	// Read before the model call: the terminal may close during it and take its Local with it.
	s := a.Summary()
	local, ok := c.s.localOf(s.TerminalID)
	if !ok {
		// Its place is unknown without its terminal; naming only the session beats renaming the project's folder.
		s.Tree = ""
	}
	go func() {
		title, err := c.s.Launch.Retitle(a)
		if err == nil {
			err = c.renamePlace(s.Tree, local, title)
		}
		if err != nil {
			c.send(errorReply(id, err))
			return
		}
		c.send(proto.NewAck(id))
	}()
	return nil
}

// renamePlace leaves the place alone for a peer whose scope can't rename it.
func (c *conn) renamePlace(tree, local, title string) error {
	if local != "" && c.s.Locals != nil {
		if !c.may("ws:local.rename") {
			return nil
		}
		return c.renameLocal(local, title)
	}
	if local != "" || tree == "" || c.s.Names == nil || !c.may("ws:worktree.rename") {
		return nil
	}
	return c.renameWorktree(tree, title)
}

func (c *conn) may(verb string) bool {
	return c.who.Check(c.workspaceScope(verb), "", "") == nil
}

func (c *conn) renameLocal(id, title string) error {
	if err := c.s.Locals.Rename(id, title); err != nil {
		return err
	}
	c.retitle(func(t terminal.Info) bool { return t.Local == id }, title)
	return nil
}

func (c *conn) renameWorktree(path, title string) error {
	if err := c.s.Names.Rename(path, title); err != nil {
		return err
	}
	c.retitle(func(t terminal.Info) bool { return t.Local == "" && inside(t.Cwd, path) }, title)
	return nil
}

func (s *Server) PlaceName(a *agent.Agent) string {
	sum := a.Summary()
	id, ok := s.localOf(sum.TerminalID)
	if id != "" {
		l, _ := s.Locals.Get(id)
		return l.Name
	}
	if !ok && sum.MainWorktree {
		// It may have run in a Local, which only its terminal knew.
		return sum.Title
	}
	return s.Names.Titles()[sum.Tree]
}

// localOf is the Local the terminal id was opened in; "" in a Worktree's.
// false when pocketd has no such terminal.
func (s *Server) localOf(id string) (string, bool) {
	if s.Terminals == nil || id == "" {
		return "", false
	}
	if t := s.Terminals.Get(id); t != nil {
		return t.Info().Local, true
	}
	return "", false
}
