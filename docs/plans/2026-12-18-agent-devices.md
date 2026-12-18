# Devices: phones beside the chat, on every machine

Date: 2026-12-18

The Simulator tab was a Mac's alone and only a person could use it. It becomes **Devices**: Android emulators on any
machine, iOS Simulators on a Mac, and both on every linked host. An agent can use them while the user watches.

## What the user gets

- The Devices panel lists this machine's devices and each linked host's. It shows one live, with touch, keys,
  rotation, screenshots, system settings, activity and an event log.
- A chat's agent opens a device and Zoes shows it beside that chat. A bar says who is using it. **Take over** stops
  the agent; **Give back** lets it go on.
- **Several at once.** Up to four devices side by side, as an iPhone and an Android phone running the same app, each with
  a header to change it, inspect it, take it over or close it. With under 200 px for each they are shown one at a time,
  with a tab for each. Those beside the first are the same page in a frame.
- **Notes.** The user freezes the screen, pins numbered notes on what is wrong and sends them to the agent, which fixes
  each and closes it. The user can reopen one.
- **Logs and crashes.** The app's log live, by level and text, and each crash with why and where in the app's own code.
- **Tests.** What the user or the agent does is recorded step by step, checks included, and runs again on that device or
  any other. A screenshot taken while recording is a step too, and the run shows its own. A run that fails says at which
  step and why, with the screen it ended on.
- What a machine still needs (SDK, acceleration, a system image, Xcode, Node) is listed with the fix.

## How it works

`internal/sim` serves one tokenised page and its API. Behind it is a `device.Driver` per platform:

| Platform | Where | Screen and input | Everything else |
|---|---|---|---|
| iOS | macOS | a serve-sim helper per Simulator | `simctl`, the helper's accessibility bridge |
| Android | any OS | the emulator's own gRPC (MJPEG to the page) | `adb` |

Ids are `<udid>` or `avd:<name>`. The tools agents call write one on a host as `<hostId>/<id>`.

**Hosts.** The page asks for `at/<hostId>/…` and pocketd proxies it over `sim.dial`, an op that turns a conn to the
host's ops socket into raw HTTP. The host serves its devices on it, never its page nor its own hosts, so one machine is
the most a request crosses. Only an owner may send `sim.dial`; an agent's terminal can't.

**Points** are fractions of the screen as it is seen, for touches, elements and screenshots alike. A Simulator on its
side still streams and takes touches upright, so the driver and the page turn them.

**The desk** is what this machine keeps about devices of any machine: notes, tests, recordings and runs. Notes and tests
are in `state/pocketd.db` (`device_notes`, `device_tests`). Every open page hears of a change over `api/desk`.

**A step** names what it was done to (label, role, id) and keeps the point only for when there is nothing to name. That
is why a test recorded on an Android phone runs on an iPhone. A run waits for each thing to show, then scrolls for it.

## Agents

Found with `tool_search`:

| Tools | For |
|---|---|
| `device_list`, `device_open`, `device_stop` | Finding a device, holding it, letting go |
| `device_snapshot`, `device_screenshot` | Reading the screen, as text or as a picture |
| `device_act` | Tap, double tap, hold, drag, swipe, scroll, pinch, type, keys, rotate |
| `device_install`, `device_launch`, `device_settings`, `device_erase` | The app, links and system settings |
| `device_logs`, `device_crashes` | Finding out why |
| `device_notes`, `device_note_close` | What the user pinned |
| `device_test` | Recording, checking, saving and running tests |

- One agent holds a device at a time, from `device_open` until `device_stop`, its chat closing, or 10 idle minutes.
- Once the user touches the device, the agent's next act is refused until it takes a snapshot. While the user has taken
  over, every act is.
- Opening a device on another machine asks the user, by the machine policy. Erasing always asks.
- An act or a snapshot says when the app died since the last one. macOS writes its report up to half a minute later, so
  on a Simulator the act says the app closed and `device_crashes` has why once it comes. A test's run waits for it.
- Typed text never reaches the event log.

`sim.show` (`sim.show.v1`) tells clients which device an agent opened. The desktop opens it beside the chat if that chat
is on screen, and leaves the keys where they were.

## Limits

- Android streams MJPEG, 5 to 10 times the bandwidth of H.264. On a slow link to a host it shows.
- An emulator started outside Zoes, without its gRPC token, is listed but can't be shown.
- Text a US keyboard can't type is pasted. On a Mac that needs pocketd in the graphical session, where its service runs.
- An app that goes by another id on the other platform has to be picked when its test runs there.
- A step on something with no label or id is done at the same point, which may be elsewhere on another device.
- Physical phones aren't covered.
