package sysstat

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestWireNamesAndOmissions(t *testing.T) {
	b, err := json.Marshal(Stats{Mem: Mem{Parts: []Part{{Name: "App"}}}, Disk: Disk{Volumes: []Volume{{}}}, Procs: []Proc{{}}})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"t", "boot", "machine", "system", "cores", "cpu", "load", "mem", "disk", "net", "procs"} {
		if _, ok := m[k]; !ok {
			t.Errorf("missing %q", k)
		}
	}
	mem := m["mem"].(map[string]any)
	for _, k := range []string{"total", "parts", "swapUsed", "swapTotal"} {
		if _, ok := mem[k]; !ok {
			t.Errorf("mem.%s missing", k)
		}
	}
	if _, ok := mem["pressure"]; ok {
		t.Error("an unknown pressure is sent as \"\"")
	}
	if _, ok := mem["parts"].([]any)[0].(map[string]any)["cache"]; ok {
		t.Error("cache:false is sent")
	}
	if _, ok := m["net"].(map[string]any)["tailnet"]; ok {
		t.Error("an empty tailnet is sent")
	}
	proc := m["procs"].([]any)[0].(map[string]any)
	for _, k := range []string{"pid", "ppid", "user", "name", "cmd", "cpuMs", "rss", "start"} {
		if _, ok := proc[k]; !ok {
			t.Errorf("proc.%s missing", k)
		}
	}
	if _, ok := proc["restricted"]; ok {
		t.Error("restricted:false is sent")
	}
	for _, k := range []string{"energyNj", "footprint", "app"} {
		if _, ok := proc[k]; ok {
			t.Errorf("an unknown %s is sent as 0", k)
		}
	}
	if _, ok := m["disk"].(map[string]any)["volumes"].([]any)[0].(map[string]any)["mount"]; !ok {
		t.Error("volume.mount missing")
	}
	b, _ = json.Marshal(Stats{})
	var empty map[string]any
	if err := json.Unmarshal(b, &empty); err != nil {
		t.Fatal(err)
	}
	if _, ok := empty["procs"]; ok {
		t.Error("procs must be omitted when empty")
	}
	for _, k := range []string{"gpu", "battery"} {
		if _, ok := empty[k]; ok {
			t.Errorf("%s must be omitted when unknown", k)
		}
	}
	for _, k := range []string{"user", "system"} {
		if _, ok := empty["cpu"].(map[string]any)[k]; ok {
			t.Errorf("cpu.%s must be omitted when unknown", k)
		}
	}
}

func TestAProcessBelongsToTheOutermostBundleItsExecutableRunsFrom(t *testing.T) {
	for exe, want := range map[string]string{
		"/Applications/Google Chrome.app/Contents/Frameworks/Google Chrome Framework.framework/Helpers/Google Chrome Helper (Renderer).app/Contents/MacOS/Google Chrome Helper (Renderer)": "Google Chrome",
		"/System/Applications/Utilities/Terminal.app/Contents/MacOS/Terminal": "Terminal",
		"/usr/bin/open":      "",
		"node":               "",
		"x/Y.app/Contents/z": "",
		"/.app/Contents/x":   "",
	} {
		if got := bundle(exe); got != want {
			t.Errorf("bundle(%q) = %q, want %q", exe, got, want)
		}
	}
}

func TestCmdIsCutOnACharacterBoundary(t *testing.T) {
	ascii := strings.Repeat("a", 300)
	for name, c := range map[string]struct{ in, want string }{
		"short":               {"ls -la", "ls -la"},
		"exactly the cap":     {ascii[:maxCmd], ascii[:maxCmd]},
		"long ascii":          {ascii, ascii[:maxCmd]},
		"2-byte at the cap":   {ascii[:maxCmd-1] + "é" + "tail", ascii[:maxCmd-1]},
		"3-byte at the cap":   {ascii[:maxCmd-2] + "日" + "tail", ascii[:maxCmd-2]},
		"4-byte ends at cap":  {ascii[:maxCmd-4] + "🙂" + "tail", ascii[:maxCmd-4] + "🙂"},
		"4-byte past the cap": {ascii[:maxCmd-3] + "🙂", ascii[:maxCmd-3]},
	} {
		got := capCmd(c.in)
		if got != c.want || !utf8.ValidString(got) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
