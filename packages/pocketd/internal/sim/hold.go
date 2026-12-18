package sim

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"pocketd/internal/device"
)

// idleAfter lets a device go when its agent has been quiet that long, so one that ended without saying so doesn't keep
// it.
const idleAfter = 10 * time.Minute

// Agent is the session using a device, as the page names it.
type Agent struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Title string `json:"title,omitempty"`
}

// hold is an agent's use of a device, and where the user stands in it.
type hold struct {
	agent Agent
	at    time.Time
	// taken is the user having the device to themselves until they give it back.
	taken bool
	// stepped is the user having used it since the agent last read the screen, so what the agent knows of it is old.
	// touches counts those uses, to tell one that came while the screen was read.
	stepped bool
	touches int
	// busy counts what the agent is doing to the device that is no one else's to meet: turning it off, erasing it. It
	// stays the agent's until that is over, even past its chat, or the next to take the device would have it go dark
	// or empty on them. leave is the agent having let go meanwhile, which happens when it is over.
	busy  int
	leave bool
	refs  map[string]device.Element
	doing doing
	// app is the one the agent last opened, and heard when the last crash it was told of was.
	app   string
	heard int64
	// news closes when the page has something new to show.
	news chan struct{}
}

// doing is the agent's latest act, for the page's log and the dot where it touched.
type doing struct {
	Seq  int      `json:"seq"`
	Text string   `json:"text"`
	X    *float64 `json:"x,omitempty"`
	Y    *float64 `json:"y,omitempty"`
}

func (h *hold) tell() {
	close(h.news)
	h.news = make(chan struct{})
}

// held is udid's hold, made on first use and cleared of an agent gone quiet. s.mu is held.
func (s *Service) held(udid string) *hold {
	h := s.holds[udid]
	if h == nil {
		h = &hold{news: make(chan struct{})}
		s.holds[udid] = h
	}
	if h.agent.ID != "" && h.busy == 0 && time.Since(h.at) > idleAfter {
		h.free()
	}
	return h
}

func (h *hold) free() {
	h.agent, h.taken, h.stepped, h.busy, h.leave, h.refs, h.app = Agent{}, false, false, 0, false, nil, ""
	h.tell()
}

var (
	errTaken   = errors.New("The user has taken this device over. Leave it until they give it back; tell them what you still need")
	errStepped = errors.New("The user used this device since you last looked. Take a device_snapshot first")
	errNotHeld = errors.New("Use device_open first")
)

// use lets a act on udid. look is a call that only looks or reads, which the user stepping in doesn't stop; open takes
// the device.
func (s *Service) use(udid string, a Agent, open, look bool) error {
	if a.ID == "" {
		return errNotHeld
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.held(udid)
	switch {
	case h.agent.ID != "" && h.agent.ID != a.ID:
		if open {
			return fmt.Errorf("%s is using this device in %q. Use another, or wait", h.agent.Name, h.agent.Title)
		}
		return errNotHeld
	case h.agent.ID == "" && !open:
		return errNotHeld
	case h.taken:
		return errTaken
	case h.stepped && !look && !open:
		return errStepped
	}
	h.at = time.Now()
	if h.agent != a {
		h.agent = a
		h.tell()
	}
	return nil
}

// seen is the screen as a just read it, from before the user's touch number touches: an agent that has it knows what
// the user did. One the user touched since is old already, and must not stand in for a later read's; an agent that lost
// the device has no use for it.
func (s *Service) seen(udid, agent string, refs map[string]device.Element, touches int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.held(udid)
	if h.agent.ID != agent || h.touches != touches {
		return
	}
	h.refs, h.stepped = refs, false
}

// Release ends a's use of udid, or of every device for "", and says whether it had any. One it is turning off or
// erasing stays its own until that is over, and is let go then.
func (s *Service) Release(agent, udid string) (had bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, h := range s.holds {
		if h.agent.ID != agent || agent == "" || udid != "" && id != udid {
			continue
		}
		had = true
		if h.busy > 0 {
			h.leave = true
			continue
		}
		h.free()
	}
	return had
}

// busy marks agent as turning udid off or erasing it, and unmarks it when that is over: the device is let go then if
// the agent let go of it meanwhile.
func (s *Service) busy(udid, agent string, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.held(udid)
	if h.agent.ID != agent {
		return
	}
	if on {
		h.busy++
		return
	}
	if h.busy = max(0, h.busy-1); h.busy == 0 && h.leave {
		h.free()
	}
}

// stepIn is what the user did from the page: take the device, give it back, or use it while the agent has it.
func (s *Service) stepIn(udid, what string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.held(udid)
	if h.agent.ID == "" {
		return
	}
	switch what {
	case "take":
		h.taken, h.stepped = true, true
		h.touches++
	case "give":
		h.taken = false
		h.at = time.Now()
	case "touch":
		h.touches++
		if h.stepped {
			return
		}
		h.stepped = true
	default:
		return
	}
	h.tell()
}

// did notes what the agent does, for whoever watches.
func (s *Service) did(udid, text string, at *device.Act) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.held(udid)
	d := doing{Seq: h.doing.Seq + 1, Text: text}
	if at != nil {
		d.X, d.Y = &at.X, &at.Y
	}
	h.doing = d
	h.tell()
}

type watching struct {
	Agent *Agent `json:"agent"`
	Taken bool   `json:"taken"`
	Doing doing  `json:"doing"`
}

// watch tells the page who uses udid and what they do. It looks each minute too, so an agent gone quiet is let go even
// when nothing else happens.
func (s *Service) watch(w http.ResponseWriter, r *http.Request, udid string) {
	feed(w, r, time.Minute, func() (watching, <-chan struct{}) {
		s.mu.Lock()
		defer s.mu.Unlock()
		h := s.held(udid)
		v := watching{Taken: h.taken, Doing: h.doing}
		if h.agent.ID != "" {
			a := h.agent
			v.Agent = &a
		}
		return v, h.news
	})
}
