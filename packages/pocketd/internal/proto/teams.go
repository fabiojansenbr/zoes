package proto

import (
	"maps"
	"slices"

	"pocketd/internal/bots"
)

// CapBots gates team.create, team.reset, team.delete and team.list: the Software house's Teams.
const CapBots = "bots.v1"

const (
	CodeUnknownTeam = "unknown_team"
	// CodeTeamExists refuses team.create on a project that already has a Team.
	CodeTeamExists = "team_exists"
)

// Team is a Software house working for one project. PM and TerminalID are its PM's current session, empty
// while the first one starts.
type Team struct {
	ID         string `json:"id"`
	Project    string `json:"project"`
	Kind       string `json:"kind"`
	PM         string `json:"pm,omitempty"`
	TerminalID string `json:"terminalId,omitempty"`
	CreatedAt  int64  `json:"createdAt"`
}

// TeamList is every Team in creation order, sent whole on hello and on each change.
type TeamList struct {
	Type  string `json:"type"`
	Teams []Team `json:"teams"`
}

func NewTeamList(teams []Team) TeamList {
	if teams == nil {
		teams = []Team{}
	}
	return TeamList{"team.list", teams}
}

// A team.create without a project makes a Scratch for it. Access is its PM's, auto when left out; a reset
// takes it again for the new PM.
var teamVerbs = map[string]verbDecoder{
	"team.create": func(f fields, m *ClientMessage) bool {
		return teamID(f, m) && f.optionalString("project", &m.Project) && teamAccess(f, m)
	},
	"team.reset":  func(f fields, m *ClientMessage) bool { return teamID(f, m) && teamAccess(f, m) },
	"team.delete": teamID,
}

func teamID(f fields, m *ClientMessage) bool {
	return f.get("teamId", &m.TeamID) && bots.ValidTeamID(m.TeamID)
}

func teamAccess(f fields, m *ClientMessage) bool {
	return f.optionalString("access", &m.Access) && (m.Access == "" || slices.Contains(Accesses, m.Access))
}

// TeamVerbs are the bots.v1 verbs, sorted.
func TeamVerbs() []string {
	return slices.Sorted(maps.Keys(teamVerbs))
}

func teamVerb(f fields, m *ClientMessage) (handled, ok bool) {
	decode, handled := teamVerbs[m.Type]
	return handled, handled && decode(f, m)
}
