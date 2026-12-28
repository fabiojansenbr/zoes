// Package instabox is a client for Instabox's sandbox API (https://instabox.sh/docs/api), signed in with an API key.
package instabox

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

const DefaultBase = "https://api.instabox.sh"

// State is what a sandbox is doing, folded from Instabox's states into the ones Zoes acts on.
type State string

const (
	Starting State = "starting"
	Running  State = "running"
	Paused   State = "paused"
	// Queued waits in line for a GPU or a Mac, and isn't billed.
	Queued State = "queued"
	Failed State = "failed"
	Gone   State = "gone"
)

// codePattern is the shape of an Instabox error code; anything else is dropped, so a body echoing the key never
// reaches a log.
var codePattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{0,63}$`)

// Error is a refusal, holding Instabox's error code and never its body.
type Error struct {
	Op     string
	Status int
	Code   string
}

func (e *Error) Error() string {
	if e.Status == http.StatusUnauthorized {
		return "Instabox doesn't accept this API key. Check it, or make a new one at instabox.sh."
	}
	switch e.Code {
	case "quota_exceeded":
		return "Your Instabox plan has no room for another sandbox. Delete one, or upgrade at instabox.sh."
	case "card_required":
		return "Instabox needs a card on your account before it makes sandboxes. Add one at instabox.sh."
	case "no_capacity", "host_unavailable":
		return "Instabox has no room for the sandbox right now. Try again in a few minutes."
	case "missing_scope":
		return "Your Instabox API key can't do that. Make one that can read, write and delete machines."
	case "queue_limit":
		return "Instabox lets you wait for no more machines at once. Leave a line first."
	case "template_not_allowed":
		return "Your Instabox plan doesn't include this kind of machine. Upgrade at instabox.sh."
	case "template_limit":
		return "Your Instabox plan has no room for more GPUs. Delete a GPU machine first."
	case "spec_not_allowed":
		return "Your Instabox plan doesn't include that size. Pick another in Settings › Sandboxes."
	case "machine_cooldown":
		return "Instabox is holding this sandbox paused. Its page on instabox.sh says until when."
	}
	return strings.TrimSpace(fmt.Sprintf("instabox %s: %d %s", e.Op, e.Status, e.Code))
}

func failure(err error) Error {
	if e, ok := errors.AsType[*Error](err); ok {
		return *e
	}
	return Error{}
}

// Unauthorized is a key Instabox no longer takes.
func Unauthorized(err error) bool { return failure(err).Status == http.StatusUnauthorized }

// NotFound is a sandbox Instabox doesn't have.
func NotFound(err error) bool { return failure(err).Status == http.StatusNotFound }

// Conflict is a request that came too late for the state its sandbox is in.
func Conflict(err error) bool { return failure(err).Status == http.StatusConflict }

// Refused is a request Instabox turned down, so it did nothing.
func Refused(err error) bool {
	status := failure(err).Status
	return status >= 400 && status < 500 && status != http.StatusRequestTimeout && status != http.StatusConflict
}

// NoneMade is a create that made nothing, whatever an earlier one with its key did: that one's sandbox would have been
// the answer.
func NoneMade(err error) bool {
	return slices.Contains([]string{"quota_exceeded", "card_required", "spec_not_allowed", "no_capacity", "queue_limit", "template_not_allowed", "template_limit"}, failure(err).Code)
}

// NoCapacity is a create that found no machine of its kind free, which could wait in line for one.
func NoCapacity(err error) bool { return failure(err).Code == "no_capacity" }

// NotReady is a sandbox still starting, or between two states, which a later try gets past.
func NotReady(err error) bool {
	code := failure(err).Code
	return code == "machine_not_running" || code == "operation_conflict"
}

// Passing is a failure that says nothing of the request itself, so a later try may get past it.
func Passing(err error) bool {
	if _, ok := errors.AsType[*url.Error](err); ok {
		return true
	}
	f := failure(err)
	return f.Status >= 500 || f.Status == http.StatusRequestTimeout || f.Code == "rate_limited"
}

type Client struct {
	Base string
	Key  string
	HTTP *http.Client
}

// New refuses redirects, which would replay the key at another host.
func New(base, key string) *Client {
	return &Client{Base: strings.TrimRight(base, "/"), Key: key, HTTP: &http.Client{Timeout: time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

type Size struct {
	VCPUs  int `json:"vcpus"`
	MemMiB int `json:"memMiB"`
}

const (
	MacOS   = "macos"
	Windows = "windows"
)

// Kind is what a machine is besides its size: its OS, "" for Linux, and on Linux its GPUs, Count of one type.
type Kind struct {
	OS    string
	GPU   string
	Count int
}

// Pauses is whether Instabox can pause such a machine; it can't keep the memory of these GPUs, nor of a Mac.
func (k Kind) Pauses() bool {
	return k.OS != MacOS && !slices.Contains([]string{"h100", "rtx5090", "rtx4090"}, k.GPU)
}

// Spec is a machine to make. Wait has it wait in line when none of its kind is free.
type Spec struct {
	Size
	Kind
	Wait bool
}

// maxGPUWait is the longest Instabox keeps a place in line for a GPU, in seconds; for a Mac it is a week, its default.
const maxGPUWait = 86400

func (s Spec) body(name string) map[string]any {
	body := map[string]any{"name": name, "metadata": map[string]string{"zoes": "1"}}
	switch {
	case s.GPU != "":
		// Its size comes with the GPUs.
		body["gpu"] = fmt.Sprintf("%s:%d", s.GPU, s.Count)
	case s.OS == MacOS:
		body["templateId"], body["acceptMinimumLease"] = MacOS, true
	default:
		if s.OS != "" {
			body["templateId"] = s.OS
		}
		if s.Size != (Size{}) {
			body["vcpus"], body["memMiB"] = s.VCPUs, s.MemMiB
		}
	}
	switch {
	case s.Wait && s.GPU != "":
		body["queue"] = map[string]int{"maxWaitSeconds": maxGPUWait}
	case s.Wait && s.OS == MacOS:
		body["queue"] = map[string]int{}
	default:
		body["failFast"] = true
	}
	return body
}

// Offer is a machine Instabox makes besides plain Linux. Size and Hourly are for one GPU when it has them, and Counts is
// how many it may have. Hours is the least a Mac is billed for.
type Offer struct {
	Kind
	Size
	Model   string
	GPUMem  int
	Counts  []int
	DiskGiB int
	Hourly  float64
	Hours   int
}

// Offers is what Instabox makes besides plain Linux, whatever the account's plan.
func (c *Client) Offers(ctx context.Context) ([]Offer, error) {
	type spec struct {
		Size
		Disk int `json:"persistentDiskGiB"`
	}
	var list struct {
		Templates []struct {
			ID       string `json:"id"`
			OS       string `json:"os"`
			Latest   bool   `json:"latest"`
			Default  spec   `json:"defaultSpec"`
			Sizes    []spec `json:"sizes"`
			GPUTypes []struct {
				Type    string  `json:"type"`
				Model   string  `json:"model"`
				Mem     int     `json:"memGiB"`
				Sizes   []spec  `json:"sizes"`
				Counts  []int   `json:"counts"`
				Hour    float64 `json:"hourUSD"`
				Default bool    `json:"default"`
			} `json:"gpuTypes"`
			License float64 `json:"licenseVCPUHourUSD"`
			Lease   struct {
				Hours int     `json:"hours"`
				Hour  float64 `json:"hourUSD"`
			} `json:"minimumLease"`
		} `json:"templates"`
	}
	if err := c.do(ctx, "GET", "/v1/templates", nil, nil, &list); err != nil {
		return nil, err
	}
	var out []Offer
	for _, t := range list.Templates {
		if !t.Latest {
			continue
		}
		// The template a create that names only the GPU gets.
		for _, g := range t.GPUTypes {
			if g.Default && len(g.Sizes) > 0 && len(g.Counts) > 0 {
				z := g.Sizes[0]
				out = append(out, Offer{Kind: Kind{GPU: g.Type}, Size: z.Size, Model: g.Model, GPUMem: g.Mem, Counts: g.Counts, DiskGiB: z.Disk, Hourly: g.Hour + z.Hourly()})
			}
		}
		switch {
		case t.ID == MacOS && t.OS == MacOS:
			out = append(out, Offer{Kind: Kind{OS: MacOS}, Size: t.Default.Size, DiskGiB: t.Default.Disk, Hourly: t.Lease.Hour, Hours: t.Lease.Hours})
		case t.ID == Windows && t.OS == Windows:
			for _, z := range append([]spec{t.Default}, t.Sizes...) {
				out = append(out, Offer{Kind: Kind{OS: Windows}, Size: z.Size, DiskGiB: z.Disk, Hourly: float64(z.VCPUs)*t.License + z.Hourly()})
			}
		}
	}
	return out, nil
}

// Account is who the key signs in as, the sizes it may make, the first the default, and Free, whose one sandbox costs
// nothing.
type Account struct {
	Name string
	// Org owns the sandboxes the key makes.
	Org   string
	Free  bool
	Sizes []Size
}

func (c *Client) Account(ctx context.Context) (Account, error) {
	var me struct {
		Login        string `json:"login"`
		OrgID        string `json:"orgId"`
		AllowedSpecs []struct {
			Size
			GPUs int `json:"gpus"`
		} `json:"allowedSpecs"`
		Org        org   `json:"org"`
		Workspaces []org `json:"workspaces"`
	}
	if err := c.do(ctx, "GET", "/v1/me", nil, nil, &me); err != nil {
		return Account{}, err
	}
	in := me.Org
	if i := slices.IndexFunc(me.Workspaces, func(o org) bool { return o.ID == me.OrgID }); i >= 0 {
		in = me.Workspaces[i]
	}
	a := Account{Name: me.Login, Org: cmp.Or(me.OrgID, in.ID), Free: in.Tier == "free"}
	for _, s := range me.AllowedSpecs {
		if s.GPUs == 0 {
			a.Sizes = append(a.Sizes, s.Size)
		}
	}
	return a, nil
}

type org struct {
	ID   string `json:"id"`
	Tier string `json:"tier"`
}

type Sandbox struct {
	ID      string `json:"id"`
	Raw     string `json:"state"`
	Runtime struct {
		Ready bool `json:"ready"`
	} `json:"runtime"`
	Spec struct {
		Size
		GPUs int `json:"gpus"`
	} `json:"spec"`
	Started time.Time `json:"runStartedAt"`
	Queue   struct {
		ID       string `json:"id"`
		Kind     string `json:"kind"`
		State    string `json:"state"`
		Position int    `json:"position"`
	} `json:"queue"`
}

func (s Sandbox) State() State {
	switch s.Queue.State {
	case "queued", "offered":
		return Queued
	case "dispatched":
		return Starting
	}
	switch s.Raw {
	case "running":
		if s.Runtime.Ready {
			return Running
		}
	// One on its way down counts as down: ssh to it is already going away.
	case "suspending", "suspended", "stopping", "stopped":
		return Paused
	case "deleting", "deleted":
		return Gone
	case "error":
		return Failed
	}
	return Starting
}

// Create starts a sandbox and gives its id before it runs. The same key gives the same sandbox, so a create that lost
// its answer can be asked again.
func (c *Client) Create(ctx context.Context, key, name string, spec Spec) (string, error) {
	var op struct {
		MachineID string `json:"machineId"`
	}
	err := c.do(ctx, "POST", "/v1/machines", spec.body(name), map[string]string{"Idempotency-Key": key}, &op)
	if err == nil && op.MachineID == "" {
		err = errors.New("instabox gave no id for the sandbox")
	}
	return op.MachineID, err
}

func (c *Client) Get(ctx context.Context, id string) (Sandbox, error) {
	var out Sandbox
	err := c.do(ctx, "GET", machine(id), nil, nil, &out)
	return out, err
}

// Access is how ssh reaches a running sandbox: Certificate signs its public key in until it expires, and CA signs the
// gateway's host key.
type Access struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	User        string `json:"username"`
	Certificate string `json:"certificate"`
	Trust       struct {
		Type string `json:"type"`
		CA   string `json:"publicKey"`
	} `json:"hostTrust"`
}

// CertificateFor is the longest Instabox signs a key for.
const CertificateFor = 24 * time.Hour

func (c *Client) Connect(ctx context.Context, id string, publicKey []byte) (Access, error) {
	var out Access
	err := c.do(ctx, "POST", machine(id)+"/connections", map[string]any{"publicKey": strings.TrimSpace(string(publicKey)), "ttlSeconds": int(CertificateFor.Seconds())}, nil, &out)
	if err == nil && (out.Host == "" || out.Port == 0 || out.User == "" || out.Certificate == "" || out.Trust.Type != "ca" || out.Trust.CA == "") {
		err = errors.New("instabox gave no way to reach the sandbox")
	}
	return out, err
}

// Pause keeps the sandbox's files and programs; nothing but Resume starts it again.
func (c *Client) Pause(ctx context.Context, id string) error {
	return c.do(ctx, "POST", machine(id)+"/suspend", map[string]any{}, nil, nil)
}

// Stop shuts the sandbox down and keeps its files, for one that can't be paused.
func (c *Client) Stop(ctx context.Context, id string) error {
	return c.do(ctx, "POST", machine(id)+"/stop", map[string]any{}, nil, nil)
}

// Resume starts the sandbox again; wait has a stopped one stand in line when no GPU is free.
func (c *Client) Resume(ctx context.Context, id string, wait bool) error {
	body := map[string]any{}
	if wait {
		body["queue"] = map[string]int{"maxWaitSeconds": maxGPUWait}
	}
	return c.do(ctx, "POST", machine(id)+"/start", body, nil, nil)
}

// LeaveLine gives up the place in line sb has. Instabox deletes one still to be created, and leaves one that waited to
// start again stopped with its files.
func (c *Client) LeaveLine(ctx context.Context, sb Sandbox) error {
	line := "/v1/gpu-queue/"
	if sb.Spec.GPUs == 0 {
		line = "/v1/mac-queue/"
	}
	return c.do(ctx, "DELETE", line+url.PathEscape(sb.Queue.ID), nil, nil, nil)
}

// Delete removes the sandbox and its disk for good, a Mac before its paid hours are over too. One already gone counts as
// deleted.
func (c *Client) Delete(ctx context.Context, id string) error {
	err := c.do(ctx, "DELETE", machine(id)+"?now=true", nil, map[string]string{"X-Confirm-Delete": id}, nil)
	if NotFound(err) {
		return nil
	}
	return err
}

func machine(id string) string { return "/v1/machines/" + url.PathEscape(id) }

func (c *Client) do(ctx context.Context, method, path string, in any, headers map[string]string, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Base+path, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("X-API-Key", c.Key)
	if method != http.MethodGet {
		req.Header.Set("Idempotency-Key", rand.Text())
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 != 2 {
		route, _, _ := strings.Cut(path, "?")
		var e struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		json.Unmarshal(raw, &e)
		if !codePattern.MatchString(e.Error.Code) {
			e.Error.Code = ""
		}
		return &Error{Op: method + " " + route[strings.LastIndex(route, "/")+1:], Status: resp.StatusCode, Code: e.Error.Code}
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(raw, out)
}

// Instabox's running rates, in dollars an hour. A paused sandbox pays only for its disk.
const (
	perVCPU = 0.004
	perGiB  = 0.00225
)

// Hourly is what size costs while it runs, on a paid plan.
func (s Size) Hourly() float64 { return float64(s.VCPUs)*perVCPU + float64(s.MemMiB)/1024*perGiB }
