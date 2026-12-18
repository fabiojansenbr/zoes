package sim

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"pocketd/internal/device"
)

const uncaught = `{"incident_id":"AB","bundleID":"dev.zoes.demo","bug_type":"309"}
{"captureTime":"2026-12-18 16:48:38.6921 +0000","procName":"Shop","procPath":"/Users/me/Library/Shop.app/Shop","coalitionName":"com.apple.CoreSimulator.SimDevice.82EC7C77-326D-4F72-BE65-BAA3F7C81A22",
 "exception":{"type":"EXC_BREAKPOINT","signal":"SIGTRAP"},"faultingThread":1,
 "threads":[{"frames":[]},{"frames":[{"imageOffset":10,"symbol":"_assertionFailure(_:)","imageIndex":1},{"imageOffset":20,"symbol":"Array.subscript.getter","imageIndex":1},{"imageOffset":30,"symbol":"Main.total(_:)","sourceFile":"main.swift","sourceLine":29,"imageIndex":0},{"imageOffset":255,"imageIndex":2}]}],
 "usedImages":[{"name":"Shop","path":"/Users/me/Library/Shop.app/Shop"},{"name":"libswiftCore.dylib","path":"/usr/lib/libswiftCore.dylib"},{"name":"UIKitCore","path":"/S/UIKitCore"}]}`

func TestASimulatorsCrashReportSaysWhyAndWhereInTheAppsOwnCode(t *testing.T) {
	r := parseReport([]byte(uncaught))
	if r.device != udid || r.App != "dev.zoes.demo" || r.ID != "AB" || r.At != time.Date(2026, 12, 18, 16, 48, 38, 692100000, time.UTC).UnixMilli() {
		t.Fatalf("%+v", r)
	}
	if r.Where != "Main.total(_:) (main.swift:29)" || r.What != "EXC_BREAKPOINT (SIGTRAP) in Array.subscript.getter" || r.Stack[3] != "0xff [UIKitCore]" {
		t.Errorf("%+v", r.Crash)
	}
	said := strings.Replace(uncaught, `"faultingThread":1`, `"faultingThread":1,"asi":{"libswiftCore.dylib":["Fatal error: Index out of range"]}`, 1)
	if r := parseReport([]byte(said)); r.What != "Fatal error: Index out of range" {
		t.Error(r.What)
	}
	for _, not := range []string{"", "{}\n{}", strings.Replace(uncaught, "com.apple.CoreSimulator.SimDevice.", "com.apple.Finder", 1), strings.Replace(uncaught, `"procPath":"/Users/me/Library/Shop.app/Shop"`, `"procPath":"/usr/bin/log"`, 1)} {
		if r := parseReport([]byte(not)); r.device != "" {
			t.Errorf("took %q", not)
		}
	}
}

func TestASimulatorsLogLineIsReadAndAnAppsNameCantBreakThePredicate(t *testing.T) {
	l, ok := parseLog([]byte(`{"messageType":"Error","timestamp":"2026-12-18 16:51:51.994036+0000","eventMessage":"No email","category":"Shop","processImagePath":"/x/Shop.app/Shop"}`), "")
	if !ok || l != (device.Line{At: 1797612711994, Level: "error", App: "Shop", Tag: "Shop", Text: "No email"}) {
		t.Fatalf("%+v", l)
	}
	if _, ok := parseLog([]byte("Filtering the log data using"), ""); ok {
		t.Error("took a line that isn't of the log")
	}
	if p := predicate(`My "App".app`); !strings.Contains(p, `"/My \"App\".app/"`) {
		t.Error(p)
	}
}

func TestThePagesLogStartsOverAndCarriesOnlyTheApps(t *testing.T) {
	here, _, iphone := two(t)
	iphone.said = []device.Line{{Text: "hello", App: "dev.zoes.demo"}, {Text: "other", App: "com.other"}}
	until := watchFeed[logged](t, here, "at/mac/api/logs?udid="+udid+"&app=dev.zoes.demo")
	until(func(v logged) bool { return v.Start })
	until(func(v logged) bool { return len(v.Lines) == 1 && v.Lines[0].Text == "hello" })
}

func TestThePageHearsOfACrashAsItHappens(t *testing.T) {
	here, android, _ := two(t)
	until := watchFeed[[]device.Crash](t, here, "api/crashes?udid="+android.udid)
	until(func(v []device.Crash) bool { return len(v) == 0 })
	android.dies(device.Crash{ID: "1", What: "boom"})
	until(func(v []device.Crash) bool { return len(v) == 1 && v[0].What == "boom" })
}

func TestAnAgentsLogIsOfTheAppItOpenedTheLastLinesFirstCounted(t *testing.T) {
	here, android, _ := two(t)
	for _, text := range []string{"one", "two", "three"} {
		android.said = append(android.said, device.Line{Text: text, Level: "info", App: "dev.zoes.demo"})
	}
	android.said = append(android.said, device.Line{Text: "noise", Level: "info", App: "com.other"})
	ask := Ask{Agent: claude, UDID: android.udid, Bundle: "dev.zoes.demo", Log: LogWant{Limit: 2}}
	do(t, here, "", "open", ask)
	do(t, here, "", "launch", ask)
	var out Logged
	if err := here.Do(t.Context(), "", "logs", ask, &out); err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(out.Lines); out.Earlier != 1 || !strings.Contains(string(b), "three") || strings.Contains(string(b), "noise") || strings.Contains(string(b), "one") {
		t.Fatalf("%+v", out)
	}
	ask.Log.App = "*"
	here.Do(t.Context(), "", "logs", ask, &out)
	if !strings.Contains(strings.Join(out.Lines, " "), "noise") {
		t.Errorf("the whole device's log is %+v", out)
	}
}

func TestAnAgentAskingForFewerLinesThanOneGetsAsManyAsOneThatDidntSay(t *testing.T) {
	here, android, _ := two(t)
	for range 130 {
		android.said = append(android.said, device.Line{Text: "tick", Level: "info", App: "dev.zoes.demo"})
	}
	ask := Ask{Agent: claude, UDID: android.udid, Log: LogWant{App: "*", Limit: -1, Minutes: -10}}
	do(t, here, "", "open", ask)
	var out Logged
	if err := here.Do(t.Context(), "", "logs", ask, &out); err != nil || len(out.Lines) != 100 || out.Earlier != 30 {
		t.Errorf("%v: %d lines after %d", err, len(out.Lines), out.Earlier)
	}
}
