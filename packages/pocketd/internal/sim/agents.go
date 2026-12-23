package sim

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mingo023/zoes-device/device"
	"github.com/mingo023/zoes-device/hub"
	"github.com/mingo023/zoes-device/tools"

	"pocketd/internal/mcp"
	"pocketd/internal/orch"
)

// ours is what the tools pocketd answers in its own way say of themselves.
var ours = map[string]string{
	"device_list": "List the iOS simulators, Android emulators and phones of this machine and of the linked machines agents may use, which are running, and the chat whose agent uses each. Pass a device's id to the other device tools.",
	"device_ui":   "Read the screen: a line for each thing on it that says something or has an id, with its type, label, value, its id where that tells it apart, and its centre as x,y fractions of the screen. Prefer this to a screenshot for finding what to tap. Tapping, typing and the like answer with what they changed on the screen, so read it again only for the whole of it.",
}

// everyday are the tools that drive a device, which a search for one lists together. The rest are found by what
// they do.
var everyday = []string{"device_list", "device_ui", "device_screenshot", "device_tap", "device_swipe", "device_type", "device_press", "device_key", "device_open_app", "device_release"}

const deviceWords = "simulator emulator ios iphone ipad android phone device"

// Tools are zoes-device's tools for agents, on this machine's devices and on linked machines'. A screenshot is saved
// and answered with its path, since pocketd's tools answer in text.
func (s *Service) Tools() []mcp.Tool {
	var list []mcp.Tool
	for _, t := range s.tools {
		run := s.onDevice(t)
		if t.Name == "device_list" {
			run = s.listFor
		}
		list = append(list, mcp.Tool{Name: t.Name, Group: "C", Description: cmp.Or(ours[t.Name], t.Description), Schema: t.Schema, Run: run})
	}
	list = append(slices.Concat(list, s.noteTools(), s.testTools()), mcp.Tool{Name: "device_release", Group: "C", Schema: releaseSchema, Run: s.releaseTool,
		Description: "Let other agents use a device you're done with, or every one you use when no device is passed. Acting on a device makes it yours until then, until this chat closes, or until you leave it alone for 10 minutes."})
	for i, t := range list {
		if slices.Contains(everyday, t.Name) {
			list[i].Keywords = deviceWords
		}
	}
	return list
}

const releaseSchema = `{"type":"object","additionalProperties":false,"properties":{"device":{"type":"string","description":"Device id from device_list."}},"required":[]}`

// releaseTool lets go of what c's agent uses, here and on linked machines.
func (s *Service) releaseTool(ctx context.Context, c *mcp.Call) (any, error) {
	var args struct{ Device string }
	if len(c.Args) > 0 {
		if err := json.Unmarshal(c.Args, &args); err != nil {
			return nil, err
		}
	}
	machine, local := s.place(args.Device)
	if machine != "" {
		return "Released", s.releaseThere(ctx, machine, c.Caller.ID, local)
	}
	s.release(c.Caller.ID, local)
	if local == "" {
		for _, m := range s.usedBy(c.Caller.ID) {
			if err := s.releaseThere(ctx, m, c.Caller.ID, ""); err != nil {
				return nil, err
			}
		}
	}
	return "Released", nil
}

func (s *Service) releaseThere(ctx context.Context, machine, agent, device string) error {
	body, err := json.Marshal(released{agent, device})
	if err != nil {
		return err
	}
	var ok any
	return s.call(ctx, machine, http.MethodPost, "api/release", bytes.NewReader(body), &ok)
}

// released is an agent's use of a device, or of every device for "", coming to its end on the device's machine.
type released struct {
	Agent  string `json:"agent"`
	Device string `json:"device,omitempty"`
}

func (s *Service) releaseFor(w http.ResponseWriter, r *http.Request) {
	var a released
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&a); err != nil {
		reply(w, http.StatusBadRequest, err)
		return
	}
	s.release(a.Agent, a.Device)
	reply(w, http.StatusOK, map[string]bool{"ok": true})
}

// onDevice runs t for an agent where the device it names is, or the one it means when it names none. What it does
// there goes into the test being recorded, and is answered with what it changed on the screen.
func (s *Service) onDevice(t tools.Tool) func(context.Context, *mcp.Call) (any, error) {
	return func(ctx context.Context, c *mcp.Call) (any, error) {
		var args struct{ Device string }
		json.Unmarshal(c.Args, &args)
		if machine, _ := s.place(args.Device); machine != "" {
			if err := s.allow(ctx, c, machine); err != nil {
				return nil, err
			}
		}
		id, body := args.Device, c.Args
		ids := []string{id}
		if id == "" {
			d, err := s.meant(ctx, c.Caller.ID)
			if err != nil {
				return nil, err
			}
			id, ids = d.ID, []string{d.ID, steady(placed{Info: d})}
			if body, err = naming(c.Args, id); err != nil {
				return nil, err
			}
		}
		if _, does := stepOf(t.Name, c.Args, nil); !does {
			return s.on(ctx, agentOf(c), "", t, id, body)
		}
		rec, els := s.watched(ctx, ids...)
		out, err := s.on(ctx, agentOf(c), "", t, id, body)
		if st, _ := stepOf(t.Name, c.Args, els); rec != nil && err == nil {
			s.tests.took(rec, st)
		}
		if did, ok := out.(string); ok && err == nil {
			return s.changes(ctx, agentOf(c), id, did), nil
		}
		return out, err
	}
}

// on runs t for a where device id is, given args that name it.
func (s *Service) on(ctx context.Context, a Agent, says string, t tools.Tool, id string, args json.RawMessage) (any, error) {
	machine, local := s.place(id)
	if machine == "" {
		return s.answer(as(ctx, a, says, t, args))
	}
	args, err := naming(args, local)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(asked{a, says, args})
	if err != nil {
		return nil, err
	}
	var out ran
	if err := s.call(ctx, machine, http.MethodPost, "api/tools/"+t.Name, bytes.NewReader(body), &out); err != nil {
		if t.Name == "device_ui" {
			s.unheard(a, id, false)
		}
		return nil, err
	}
	if out.Image != nil {
		return s.answer(tools.Image{Data: out.Image, MimeType: out.MimeType}, nil)
	}
	return out.Result, nil
}

// act runs the tool called name on device id for a, shown as what says.
func (s *Service) act(ctx context.Context, a Agent, says, name, id string, args map[string]any) (any, error) {
	i := slices.IndexFunc(s.tools, func(t tools.Tool) bool { return t.Name == name })
	if i < 0 {
		return nil, errors.New("There is no " + name)
	}
	all := map[string]any{"device": id}
	maps.Copy(all, args)
	body, err := json.Marshal(all)
	if err != nil {
		return nil, err
	}
	return s.on(ctx, a, says, s.tools[i], id, body)
}

// answer is a tool's result as text can carry it.
func (s *Service) answer(out any, err error) (any, error) {
	img, ok := out.(tools.Image)
	if err != nil || !ok {
		return out, err
	}
	path, err := s.keep(img.Data, ".jpg")
	if err != nil {
		return nil, err
	}
	return map[string]string{"path": path}, nil
}

// agentOf is the agent that makes c. A chat with no title yet goes by its folder's name, as it does in the sidebar.
func agentOf(c *mcp.Call) Agent {
	title := c.Caller.Title
	if title == "" && c.Caller.Cwd != "" {
		title = filepath.Base(c.Caller.Cwd)
	}
	return Agent{ID: c.Caller.ID, Title: title}
}

// asked is a tool's call as it crosses machines.
type asked struct {
	Agent Agent           `json:"agent"`
	Says  string          `json:"says,omitempty"`
	Args  json.RawMessage `json:"args"`
}

// ran is a tool's result as it crosses machines.
type ran struct {
	Result   any    `json:"result,omitempty"`
	Image    []byte `json:"image,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

// runFor runs a tool here for an agent on the machine at the other end of a Tunnel.
func (s *Service) runFor(w http.ResponseWriter, r *http.Request) {
	i := slices.IndexFunc(s.tools, func(t tools.Tool) bool { return t.Name == r.PathValue("name") })
	if i < 0 {
		http.NotFound(w, r)
		return
	}
	var a asked
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&a); err != nil {
		reply(w, http.StatusBadRequest, err)
		return
	}
	out, err := as(r.Context(), a.Agent, a.Says, s.tools[i], a.Args)
	if err != nil {
		reply(w, http.StatusUnprocessableEntity, err)
		return
	}
	if img, ok := out.(tools.Image); ok {
		reply(w, http.StatusOK, ran{Image: img.Data, MimeType: img.MimeType})
		return
	}
	reply(w, http.StatusOK, ran{Result: out})
}

// changes is did, what a tool answered an agent that acted on device id, with what that changed on its screen as
// the device's machine tells it.
func (s *Service) changes(ctx context.Context, a Agent, id, did string) string {
	machine, local := s.place(id)
	if machine == "" {
		return did + "\n" + s.after(ctx, a, id, false)
	}
	body, err := json.Marshal(looked{a, local, s.unheard(a, id, false)})
	if err != nil {
		return did
	}
	var now string
	// A machine on a Zoes from before this tells nothing.
	if err := s.call(ctx, machine, http.MethodPost, "api/changes", bytes.NewReader(body), &now); err != nil {
		return did
	}
	s.unheard(a, id, true)
	return did + "\n" + now
}

// unheard keeps whether an answer to a about the screen of id, a linked machine's device, arrived, and reports
// whether the one before it didn't. That machine takes what it answers as told.
func (s *Service) unheard(a Agent, id string, arrived bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := a.ID + " " + id
	before := s.missed[key]
	if arrived {
		delete(s.missed, key)
	} else {
		s.missed[key] = true
	}
	return before
}

// looked is an agent asking the machine a device is on what its last act changed on the screen. Untold is the agent
// not having got the answer to the time before, which that machine took as told.
type looked struct {
	Agent  Agent  `json:"agent"`
	Device string `json:"device"`
	Untold bool   `json:"untold,omitempty"`
}

func (s *Service) changesFor(w http.ResponseWriter, r *http.Request) {
	var a looked
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&a); err != nil {
		reply(w, http.StatusBadRequest, err)
		return
	}
	reply(w, http.StatusOK, s.after(r.Context(), a.Agent, a.Device, a.Untold))
}

// listFor lists this machine's devices and those of the machines the user lets agents use.
func (s *Service) listFor(ctx context.Context, _ *mcp.Call) (any, error) {
	all, problems := s.here(ctx)
	machines, there := s.elsewhere(ctx, s.listWait)
	barred := func(machine string) bool { return s.Machines.Agents(machine) == "nothing" }
	there = slices.DeleteFunc(there, func(d placed) bool { return barred(d.Machine) })
	machines = slices.DeleteFunc(machines, func(m Machine) bool { return barred(m.ID) })
	return roster(append(all, there...), problems, machines), nil
}

// roster is the devices as an agent reads them, a line each, with what keeps others from showing.
func roster(devices []placed, problems []hub.Problem, machines []Machine) string {
	var running, off, b strings.Builder
	for _, d := range devices {
		to := &off
		if d.Booted {
			to = &running
		}
		os := d.OS
		if d.Platform == device.Android {
			os = "Android " + os
		}
		fmt.Fprintf(to, "%s: %s, %s", d.ID, d.Name, strings.Join(strings.Fields(os+" "+string(d.Kind)), " "))
		if i := slices.IndexFunc(machines, func(m Machine) bool { return m.ID == d.Machine }); i >= 0 {
			to.WriteString(", on " + machines[i].Name)
		}
		if d.UsedBy != nil {
			fmt.Fprintf(to, ", used by the chat %q", cmp.Or(d.UsedBy.Title, "New chat"))
		}
		to.WriteString("\n")
	}
	if running.Len() > 0 {
		b.WriteString("Running:\n" + running.String())
	}
	if off.Len() > 0 {
		b.WriteString("Off, started by using one:\n" + off.String())
	}
	if len(devices) == 0 {
		b.WriteString("No devices.\n")
	}
	for _, p := range problems {
		fmt.Fprintf(&b, "No %s devices: %s\n", p.Platform, p.Message)
	}
	for _, m := range machines {
		if m.Error != "" {
			fmt.Fprintf(&b, "%s: %s\n", m.Name, m.Error)
		}
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// allow lets c's agent use machine's devices. The user is asked once for an agent on a machine, and again once they
// change what agents may do there.
func (s *Service) allow(ctx context.Context, c *mcp.Call, machine string) error {
	may, key := s.Machines.Agents(machine), c.Caller.ID+" "+machine
	if may == "nothing" || may == "" {
		// What was allowed before ended here: put back as it was, the machine asks again.
		s.mu.Lock()
		delete(s.allowed, key)
		s.mu.Unlock()
		return &orch.Failure{Code: orch.CodeForbidden, Message: "That machine isn't available to agents"}
	}
	s.mu.Lock()
	as, ok := s.allowed[key]
	s.mu.Unlock()
	if ok && as == may {
		return nil
	}
	gate, ok := c.Host.(interface {
		AuthorizeMachine(context.Context, string, string, string, string, bool) (string, error)
	})
	if !ok {
		return &orch.Failure{Code: orch.CodeUnavailable, Message: "Machine approval is unavailable"}
	}
	if _, err := gate.AuthorizeMachine(ctx, c.Caller.ID, machine, "device", "Use its simulators and devices", false); err != nil {
		return err
	}
	s.mu.Lock()
	s.allowed[key] = may
	s.mu.Unlock()
	return nil
}

// Closed ends what agent was allowed and the devices it used.
func (s *Service) Closed(agent string) {
	s.tests.left(agent)
	s.release(agent, "")
	for _, m := range s.usedBy(agent) {
		s.forget(agent, m)
	}
}

// Rechecked ends the use of linked machines' devices that the user no longer allows as they did.
func (s *Service) Rechecked() {
	if s.Machines == nil {
		return
	}
	s.mu.Lock()
	allowed := maps.Clone(s.allowed)
	s.mu.Unlock()
	for key, as := range allowed {
		if agent, machine, _ := strings.Cut(key, " "); s.Machines.Agents(machine) != as {
			s.forget(agent, machine)
		}
	}
}

// usedBy is the linked machines whose devices agent was let use.
func (s *Service) usedBy(agent string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for key := range s.allowed {
		if m, ok := strings.CutPrefix(key, agent+" "); ok {
			out = append(out, m)
		}
	}
	return out
}

// forget has agent ask again before it uses machine's devices, and lets go of those it has. A machine that can't be
// told lets them go by itself, once the agent has been quiet there.
func (s *Service) forget(agent, machine string) {
	s.mu.Lock()
	delete(s.allowed, agent+" "+machine)
	s.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), s.listWait)
		defer cancel()
		s.releaseThere(ctx, machine, agent, "")
	}()
}
