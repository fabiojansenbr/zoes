package wsserver

import (
	"errors"
	"os"
	"slices"
	"sync"
	"time"

	"pocketd/internal/launch"
	"pocketd/internal/proto"
	"pocketd/internal/teams"
)

// withTeams subscribes c to team.list when it speaks bots.v1.
func (c *conn) withTeams(caps []string) <-chan []byte {
	if c.s.Teams == nil || !slices.Contains(caps, proto.CapBots) || c.stopTeams != nil {
		return nil
	}
	var msgs <-chan []byte
	msgs, c.stopTeams = c.s.Teams.Subscribe()
	return msgs
}

// teamVerb serves team.create, team.reset and team.delete; without the cap they are as unknown as they
// were before it. A create or reset answers once its PM runs, which takes a while; the conn's other
// messages don't wait for it.
func (c *conn) teamVerb(m proto.ClientMessage) error {
	if c.s.Teams == nil || !slices.Contains(c.caps, proto.CapBots) {
		return proto.ErrMalformed
	}
	w, key := launchWho(c.who), "team:"+m.TeamID+":"+c.key+":"+m.ID
	switch m.Type {
	case "team.create":
		go func() { c.teamDone(m, c.s.createTeam(w, key, m.TeamID, m.Project, m.Access)) }()
	case "team.reset":
		go func() { c.teamDone(m, c.s.resetTeam(w, key, m.TeamID, m.Access)) }()
	default:
		c.teamDone(m, c.s.Teams.Delete(m.TeamID))
	}
	return nil
}

func (c *conn) teamDone(m proto.ClientMessage, err error) {
	var failed *launch.Failure
	switch {
	case err == nil:
		c.send(proto.NewAck(m.ID))
		return
	case errors.Is(err, errUnknownProject):
		c.send(proto.NewErrorCode(m.ID, proto.CodeUnknownProject, err.Error()))
	case errors.Is(err, teams.ErrUnknown):
		c.send(proto.NewErrorCode(m.ID, proto.CodeUnknownTeam, err.Error()))
	case errors.Is(err, teams.ErrProjectTaken):
		c.send(proto.NewErrorCode(m.ID, proto.CodeTeamExists, err.Error()))
	case errors.As(err, &failed):
		c.send(proto.NewCodedError(m.ID, failed.Code, failed.Message, failed.Detail))
	default:
		c.send(proto.NewError(m.ID, err.Error()))
	}
	// The client shows its change before asking; the list as it stands takes a refused one back.
	c.send(proto.NewTeamList(c.s.Teams.List()))
}

// createTeam makes Team id in project, or in a new Scratch when project is empty, and starts its PM. A PM
// that can't start takes the Team, and the Scratch made for it, back.
func (s *Server) createTeam(w launch.Who, key, id, project, access string) error {
	scratch := ""
	if project == "" {
		var err error
		if scratch, err = teams.Scratch(s.Scratches, id); err != nil {
			return err
		}
		if err := s.Registry.AddProject(scratch, nil); err != nil {
			os.RemoveAll(scratch)
			return err
		}
		project = scratch
	} else if !slices.Contains(s.Registry.Load().Projects, project) {
		return errUnknownProject
	}
	t, err := s.Teams.Create(id, project, time.Now())
	if err == nil {
		if err = s.startPM(w, key, t, access); err != nil {
			s.Teams.Delete(id)
		}
	}
	if err != nil && scratch != "" {
		s.Registry.RemoveProject(scratch)
		os.RemoveAll(scratch)
	}
	return err
}

// resetTeam starts a new PM for Team id. The old one stays an ordinary session, and the team folder stays.
func (s *Server) resetTeam(w launch.Who, key, id, access string) error {
	t, ok := s.Teams.Get(id)
	if !ok {
		return teams.ErrUnknown
	}
	return s.startPM(w, key, t, access)
}

func (s *Server) startPM(w launch.Who, key string, t proto.Team, access string) error {
	r := s.run(w, key, teams.PMSpec(t, access))
	if r.Err != nil {
		return r.Err
	}
	return s.Teams.SetPM(t.ID, r.AgentID, r.TerminalID)
}

// run starts spec as agent.create does, through the orchestrator when there is one, and waits for it.
func (s *Server) run(w launch.Who, requestID string, spec proto.LaunchSpec) launch.Result {
	progress, creating := func(string, string) {}, func(launch.Creating) {}
	if s.Orch == nil {
		return s.Launch.Create(w, requestID, spec, progress, creating)
	}
	var once sync.Once
	done := make(chan launch.Result, 1)
	s.started(w, requestID, spec, progress, creating, func(r launch.Result) { once.Do(func() { done <- r }) })
	return <-done
}
