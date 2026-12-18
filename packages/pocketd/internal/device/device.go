// Package device is what pocketd needs of a phone it shows, whichever platform it runs. A driver answers for one
// platform's devices on this machine: internal/sim for iOS Simulators, internal/android for Android emulators.
package device

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
)

const (
	IOS     = "ios"
	Android = "android"
)

// Device is a Simulator or an emulator. UDID is its id among this machine's devices.
type Device struct {
	UDID     string `json:"udid"`
	Name     string `json:"name"`
	OS       string `json:"os"`
	Platform string `json:"platform"`
	Booted   bool   `json:"booted"`
}

// Need is one thing a platform needs on this machine. Found is what was found, or nil when it is missing.
type Need struct {
	Key   string  `json:"k"`
	Name  string  `json:"name"`
	Why   string  `json:"why"`
	Found *string `json:"found"`
	// Cmd installs it; Ask is what to ask an agent when no one command does; Act is a button of the page's.
	Cmd string `json:"cmd,omitempty"`
	Ask string `json:"ask,omitempty"`
	Act string `json:"act,omitempty"`
	// After names the need that has to be met first.
	After string `json:"after,omitempty"`
}

// Setup is whether one platform can run here.
type Setup struct {
	Platform string `json:"platform"`
	Needs    []Need `json:"needs"`
	// Creates says the driver makes devices, for a machine that has none.
	Creates bool `json:"creates,omitempty"`
}

func (s Setup) Ready() bool {
	for _, n := range s.Needs {
		if n.Found == nil {
			return false
		}
	}
	return true
}

type App struct {
	BundleID string  `json:"bundleId"`
	Name     string  `json:"name"`
	Version  *string `json:"version"`
	Icon     *string `json:"icon"`
}

type Activity struct {
	CPU   float64 `json:"cpu"`
	MemMB int     `json:"memMB"`
}

// Element is one thing on screen. Its box is in fractions of the screen, as the page's touches are.
type Element struct {
	ID      string  `json:"id,omitempty"`
	Role    string  `json:"role"`
	Label   string  `json:"label,omitempty"`
	Value   string  `json:"value,omitempty"`
	Enabled bool    `json:"enabled"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	W       float64 `json:"w"`
	H       float64 `json:"h"`
}

func (e Element) Center() (x, y float64) { return clamp(e.X + e.W/2), clamp(e.Y + e.H/2) }

func clamp(v float64) float64 { return min(1, max(0, v)) }

// Act is one thing done to a device. Points are fractions of the screen.
type Act struct {
	// Kind is one of Touches, or type, key or rotate.
	Kind string  `json:"kind"`
	X    float64 `json:"x,omitempty"`
	Y    float64 `json:"y,omitempty"`
	X2   float64 `json:"x2,omitempty"`
	Y2   float64 `json:"y2,omitempty"`
	// Scale is how many times as large a pinch makes what is at X, Y.
	Scale  float64 `json:"scale,omitempty"`
	Text   string  `json:"text,omitempty"`
	Key    string  `json:"key,omitempty"`
	Orient string  `json:"orient,omitempty"`
}

// Levels of a log line, the least first. A platform's own are the nearest of these.
var Levels = []string{"debug", "info", "warn", "error", "fatal"}

// Line is one line of a device's log. App is the app it came from, or its process where that is no app.
type Line struct {
	At    int64  `json:"at"`
	Level string `json:"level"`
	App   string `json:"app,omitempty"`
	Tag   string `json:"tag,omitempty"`
	Text  string `json:"text"`
}

// LogAsk is which lines of a device's log are wanted: those of App, or of the whole device for "", from Since on. Follow
// goes on with new ones until the context ends.
type LogAsk struct {
	App    string
	Since  time.Time
	Follow bool
}

// Crash is an app that died, or stopped answering, which Hang says. What is the reason in a line, Where the app's own
// code nearest to it, and Stack the frames of the thread it happened on.
type Crash struct {
	ID    string   `json:"id"`
	At    int64    `json:"at"`
	App   string   `json:"app"`
	Hang  bool     `json:"hang,omitempty"`
	What  string   `json:"what"`
	Where string   `json:"where,omitempty"`
	Stack []string `json:"stack,omitempty"`
	// Soon says the app is gone and its report, with What and Where, is still to come.
	Soon bool `json:"reportComing,omitempty"`
}

// MaxStack is how many frames of a crash are kept: what went wrong is near the top.
const MaxStack = 40

// Keys an Act may press. A driver refuses one its platform lacks.
var Keys = []string{"home", "back", "recents", "enter", "delete", "tab", "escape", "up", "down", "left", "right"}

// ErrUnsupported is a call the platform has no way to answer.
var ErrUnsupported = errors.New("This device can't do that")

type Driver interface {
	// Owns reports whether udid is written as this driver's are. It says nothing of whether the device exists.
	Owns(udid string) bool
	Setup(ctx context.Context) Setup
	Devices(ctx context.Context) ([]Device, error)
	// Create makes a device, for a driver whose Setup says it does.
	Create(ctx context.Context) (Device, error)
	// Start boots udid if it isn't and gets its screen and input ready for Serve.
	Start(ctx context.Context, udid string) error
	Stop(ctx context.Context, udid string) error
	// Serve answers a started device's screen, input and app feed: what is stream.mjpeg, stream.avcc, ws or appstate.
	Serve(w http.ResponseWriter, r *http.Request, udid, what string)
	App(ctx context.Context, udid, bundle string) (*App, error)
	Activity(ctx context.Context, udid string, pid int) *Activity
	// Screenshot writes a PNG of the screen at path.
	Screenshot(ctx context.Context, udid, path string) error
	// Settings is each setting the device has, by the page's names.
	Settings(ctx context.Context, udid string) (map[string]any, error)
	Set(ctx context.Context, udid, option, value string) error
	Elements(ctx context.Context, udid string) ([]Element, error)
	Act(ctx context.Context, udid string, a Act) error
	// Install installs the app at path, a .apk or a .app directory, and returns its bundle id.
	Install(ctx context.Context, udid, path string) (string, error)
	// Launch opens an installed app. One already running comes to the front as it was, or for fresh starts over.
	Launch(ctx context.Context, udid, bundle string, fresh bool) error
	OpenURL(ctx context.Context, udid, url string) error
	// Logs gives on the lines q asks for as they come, the oldest first.
	Logs(ctx context.Context, udid string, q LogAsk, on func(Line)) error
	// Crashes is the apps that died on udid lately, the newest first.
	Crashes(ctx context.Context, udid string) ([]Crash, error)
	// Erase returns the device to a first boot, and leaves it booted.
	Erase(ctx context.Context, udid string) error
}

// Found is a Need's answer: nil for "".
func Found(v string) *string {
	if v = strings.TrimSpace(v); v == "" {
		return nil
	}
	return &v
}

// LastLine is the last line of a tool's output that says something, which is where they put what went wrong.
func LastLine(out string) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
