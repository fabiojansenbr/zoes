// Package bots is the Software house: the roles of its Bots, the Claude Code plugin they run from, and the
// guard every one of them runs under. A Bot is a claude session started with the plugin's agent for its role.
package bots

import (
	"fmt"
	"slices"
	"strings"
)

// Plugin is the name of the Claude Code plugin the Bots' agents and skills ship in.
const Plugin = "software-house"

// Role is a Bot's role id, as its agent file is named: agents/<role>.md.
type Role string

const (
	PM       Role = "pm"
	TechLead Role = "tech-lead"
	Dev      Role = "dev"
	Designer Role = "designer"
	QA       Role = "qa"
	DevOps   Role = "devops"
)

// Spec is what a client and the PM are told of a role.
type Spec struct {
	ID          Role   `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Roles are the Software house's Bots, the PM first.
var Roles = []Spec{
	{PM, "PM", "The client's only contact: clarifies the request, writes the spec, hires the other bots and hands the go-live to the client."},
	{TechLead, "Tech Lead", "Writes the technical design, splits it into tasks and reviews every Dev's pull request against the spec."},
	{Dev, "Dev", "Implements one task in its own worktree, tests it and opens a pull request."},
	{Designer, "Designer", "Draws clickable HTML mockups in the project's own style for the client to approve."},
	{QA, "QA", "Runs the app from a pull request's branch and reports pass or fail for each acceptance criterion, with screenshots."},
	{DevOps, "DevOps", "Sets up CI/CD in GitHub Actions and deploys branches to staging; never sees a secret's value."},
}

// Hireable are the roles a Bot hires with delegate_task: every one but the PM, who is made with its Team.
func Hireable() []Spec { return Roles[1:] }

// ParseRole is s as a Role, or an error naming the ones there are.
func ParseRole(s string) (Role, error) {
	if i := slices.IndexFunc(Roles, func(r Spec) bool { return string(r.ID) == s }); i >= 0 {
		return Roles[i].ID, nil
	}
	return "", fmt.Errorf("%q is no bot; the bots are %s", s, ids(Roles))
}

// ParseHireable is s as a role delegate_task may hire.
func ParseHireable(s string) (Role, error) {
	r, err := ParseRole(s)
	if err == nil && r == PM {
		err = fmt.Errorf("the PM comes with its team and can't be hired; hire one of %s", ids(Hireable()))
	}
	return r, err
}

// Spec is r's entry in Roles; the zero Spec for a role that isn't one.
func (r Role) Spec() Spec {
	if i := slices.IndexFunc(Roles, func(s Spec) bool { return s.ID == r }); i >= 0 {
		return Roles[i]
	}
	return Spec{}
}

// Agent is how claude's --agent names r's agent in the plugin.
// Unhired is why a Bot's delegate_task that names no bot is refused: a Bot's child is a Bot too, or it would
// run outside the guard, on the user's own GitHub login.
func Unhired() error {
	return fmt.Errorf("a Software house bot hires with bot: one of %s", ids(Hireable()))
}

func (r Role) Agent() string { return Plugin + ":" + string(r) }

func ids(specs []Spec) string {
	var out []string
	for _, r := range specs {
		out = append(out, string(r.ID))
	}
	return strings.Join(out, ", ")
}

// Bot is a session's place in the Software house: its role, and the Team it works for. A Bot hired by a
// session outside any Team has no Team, and so no team folder.
type Bot struct {
	Role Role   `json:"role"`
	Team string `json:"team,omitempty"`
}
