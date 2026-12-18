package android

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"pocketd/internal/device"
)

// Prefix starts the id of every emulator here; the rest is its AVD's name.
const Prefix = "avd:"

const bootWithin = 3 * time.Minute

// Manager is the device.Driver of this machine's Android emulators.
type Manager struct {
	// Env is the login shell's environment, read on each call so an SDK installed since is found.
	Env func() []string
	// Dir keeps each emulator's log.
	Dir string

	// accel remembers that acceleration works: asking takes the emulator seconds.
	accel atomic.Bool
	// booting keeps two opens of one device from starting it twice.
	booting sync.Mutex
	mu      sync.Mutex
	screens map[string]*screen
	// reading has a lock per device for Elements.
	reading sync.Map
}

func New(env func() []string, dir string) *Manager {
	return &Manager{Env: env, Dir: dir, screens: map[string]*screen{}}
}

func (m *Manager) Owns(udid string) bool {
	name, ok := strings.CutPrefix(udid, Prefix)
	return ok && avdName.MatchString(name)
}

func (m *Manager) sdk() sdk {
	home, _ := os.UserHomeDir()
	return find(m.Env(), home)
}

const askSDK = "Set up the Android emulator on this machine so Zoes can show it: install the Android SDK command-line tools, then with sdkmanager install `platform-tools`, `emulator` and the newest `system-images;android-*;google_apis_playstore` image for this machine's processor. Make sure ANDROID_HOME in my login shell points to that SDK."

func (m *Manager) Setup(ctx context.Context) device.Setup {
	s := m.sdk()
	out := device.Setup{Platform: device.Android, Creates: true}
	tools, why := "", "The emulator and adb"
	if exists(s.emulator()) && exists(s.adb()) {
		tools = "Android SDK in " + tilde(s.root)
	} else if at := getenv(m.Env(), "ANDROID_HOME"); at != "" && !exists(at) {
		why = "ANDROID_HOME points to " + tilde(at) + ", which isn't there"
	}
	out.Needs = append(out.Needs, device.Need{Key: "sdk", Name: "Android SDK", Why: why, Found: device.Found(tools), Ask: askSDK})
	// Without hardware acceleration an emulator takes minutes to boot and can't be used.
	accel := ""
	if tools != "" {
		if !m.accel.Load() {
			_, err := s.run(ctx, 10*time.Second, s.emulator(), "-accel-check")
			m.accel.Store(err == nil)
		}
		if m.accel.Load() {
			accel = map[string]string{"linux": "KVM", "darwin": "Hypervisor", "windows": "Windows Hypervisor Platform"}[runtime.GOOS]
		}
	}
	out.Needs = append(out.Needs, device.Need{Key: "accel", Name: "Hardware acceleration", Why: accelWhy[runtime.GOOS], Found: device.Found(accel), After: "sdk",
		Ask: "The Android emulator on this machine has no hardware acceleration (`emulator -accel-check` fails). Find out why and fix it: " + accelWhy[runtime.GOOS] + "."})
	images := ""
	if have := s.list(); len(have) == 1 {
		images = "1 emulator"
	} else if len(have) > 1 {
		images = fmt.Sprintf("%d emulators", len(have))
	} else if img := s.images(); len(img) > 0 {
		images = release(fmt.Sprintf("android-%d", img[0].api)) + " system image"
	}
	out.Needs = append(out.Needs, device.Need{Key: "image", Name: "An emulator or a system image", Why: "The Android the emulator runs", Found: device.Found(images), Ask: askSDK, After: "sdk"})
	return out
}

var accelWhy = map[string]string{
	"linux":   "Your user needs access to /dev/kvm, often through the kvm group",
	"darwin":  "The emulator needs macOS's Hypervisor framework",
	"windows": "Turn on Windows Hypervisor Platform in Windows Features",
}

func tilde(path string) string {
	if home, err := os.UserHomeDir(); err == nil {
		if rest, ok := strings.CutPrefix(path, home+string(filepath.Separator)); ok {
			return "~" + string(filepath.Separator) + rest
		}
	}
	return path
}

// run runs one of the SDK's tools and returns what it printed; an error is the last line it said.
func (s sdk) run(ctx context.Context, limit time.Duration, bin string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	// adb's first call starts its server, which holds on to the output.
	cmd.WaitDelay = time.Second
	var errs strings.Builder
	cmd.Stderr = &errs
	out, err := cmd.Output()
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil
	}
	if ctx.Err() != nil {
		return "", fmt.Errorf("%s took too long", strings.TrimSuffix(filepath.Base(bin), ".exe"))
	}
	if err != nil {
		if last := device.LastLine(errs.String()); last != "" {
			err = errors.New(last)
		} else if last := device.LastLine(string(out)); last != "" {
			err = errors.New(last)
		}
	}
	return string(out), err
}

func (m *Manager) Devices(ctx context.Context) ([]device.Device, error) {
	out := []device.Device{}
	up := running()
	for _, a := range m.sdk().list() {
		_, on := up[a.name]
		out = append(out, device.Device{UDID: Prefix + a.name, Name: a.title, OS: a.os, Platform: device.Android, Booted: on})
	}
	slices.SortStableFunc(out, func(a, b device.Device) int {
		if a.Booted != b.Booted {
			if a.Booted {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out, nil
}

func (m *Manager) Create(ctx context.Context) (device.Device, error) {
	a, err := m.sdk().create()
	if err != nil {
		return device.Device{}, err
	}
	return device.Device{UDID: Prefix + a.name, Name: a.title, OS: a.os, Platform: device.Android}, nil
}

// emulator is one that runs, as it tells of itself in the file it keeps while it does.
type emulator struct {
	serial string
	grpc   int
	token  string
}

// running is the emulators up now, by AVD name.
func running() map[string]emulator {
	out := map[string]emulator{}
	for _, dir := range discovery() {
		files, _ := filepath.Glob(filepath.Join(dir, "pid_*.ini"))
		for _, path := range files {
			ini := readINI(path)
			name := ini["avd.id"]
			if name == "" {
				name = ini["avd.name"]
			}
			port, _ := strconv.Atoi(ini["grpc.port"])
			// One that was killed leaves its file behind.
			if name == "" || ini["port.serial"] == "" || !listens(ini["port.serial"]) {
				continue
			}
			out[name] = emulator{serial: "emulator-" + ini["port.serial"], grpc: port, token: ini["grpc.token"]}
		}
	}
	return out
}

func listens(port string) bool {
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", port), 300*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func discovery() []string {
	home, _ := os.UserHomeDir()
	tail := filepath.Join("avd", "running")
	switch runtime.GOOS {
	case "darwin":
		return []string{filepath.Join(home, "Library/Caches/TemporaryItems", tail)}
	case "windows":
		return []string{filepath.Join(os.Getenv("LOCALAPPDATA"), "Temp", tail)}
	}
	out := []string{filepath.Join(home, ".android", tail), filepath.Join(os.TempDir(), "android-"+os.Getenv("USER"), tail)}
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		out = append(out, filepath.Join(dir, tail))
	} else {
		// A service may start without it, while the emulator a Terminal started has it.
		out = append(out, filepath.Join("/run/user", strconv.Itoa(os.Getuid()), tail))
	}
	return out
}

// Start boots udid if it isn't and waits for Android to be up.
func (m *Manager) Start(ctx context.Context, udid string) error {
	m.booting.Lock()
	defer m.booting.Unlock()
	return m.boot(ctx, udid)
}

func (m *Manager) boot(ctx context.Context, udid string, extra ...string) error {
	s := m.sdk()
	name := strings.TrimPrefix(udid, Prefix)
	list := s.list()
	i := slices.IndexFunc(list, func(a avd) bool { return a.name == name })
	if i < 0 {
		return errors.New("This emulator is gone")
	}
	ctx, cancel := context.WithTimeout(ctx, bootWithin)
	defer cancel()
	var exited chan error
	log := filepath.Join(m.Dir, name+".log")
	if _, on := running()[name]; !on {
		var err error
		if exited, err = m.spawn(s, list[i], log, extra); err != nil {
			return err
		}
	}
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		if e, on := running()[name]; on {
			if e.grpc == 0 || e.token == "" {
				return errors.New("This emulator was started outside Zoes, which can't show it. Close it and open it here")
			}
			if out, err := s.run(ctx, 5*time.Second, s.adb(), "-s", e.serial, "shell", "getprop sys.boot_completed"); err == nil && strings.TrimSpace(out) == "1" {
				m.screenOf(udid, e)
				if strings.HasPrefix(name, madePrefix) {
					// The keyboard's stylus tutorial covers the first field typed in, where no stylus is.
					_, _ = s.run(ctx, 5*time.Second, s.adb(), "-s", e.serial, "shell", "settings put secure stylus_handwriting_enabled 0")
				}
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return errors.New("Android didn't finish starting. Its log is " + tilde(log))
		case <-exited:
			return errors.New(whyExited(log))
		case <-tick.C:
		}
	}
}

func (m *Manager) spawn(s sdk, a avd, log string, extra []string) (chan error, error) {
	if err := os.MkdirAll(m.Dir, 0o755); err != nil {
		return nil, err
	}
	port, err := freePort()
	if err != nil {
		return nil, err
	}
	out, err := os.Create(log)
	if err != nil {
		return nil, err
	}
	defer out.Close()
	env := m.Env()
	gpu := "auto"
	// With no display to open, the emulator hangs looking for one.
	if runtime.GOOS == "linux" && getenv(env, "DISPLAY") == "" {
		gpu = "swiftshader_indirect"
	}
	args := append([]string{"-avd", a.name, "-no-window", "-no-audio", "-no-boot-anim", "-no-metrics", "-gpu", gpu, "-grpc", strconv.Itoa(port), "-grpc-use-token"}, extra...)
	cmd := exec.Command(s.emulator(), args...)
	cmd.Env = append(slices.Clone(env), "ANDROID_HOME="+s.root, "ANDROID_SDK_ROOT="+s.root, "ANDROID_AVD_HOME="+a.home)
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" && getenv(env, "XDG_RUNTIME_DIR") == "" {
		cmd.Env = append(cmd.Env, "XDG_RUNTIME_DIR="+dir)
	}
	cmd.Stdout, cmd.Stderr = out, out
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	return exited, nil
}

// whyExited is the emulator's own reason, from the log of one that stopped before it was up.
func whyExited(log string) string {
	b, _ := os.ReadFile(log)
	why := ""
	for line := range strings.Lines(string(b)) {
		level, text, ok := strings.Cut(line, "|")
		if ok && (strings.Contains(level, "ERROR") || strings.Contains(level, "FATAL")) {
			why = strings.TrimSpace(text)
		}
	}
	if why == "" {
		return "The emulator stopped while starting. Its log is " + tilde(log)
	}
	return "The emulator didn't start: " + why
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func (m *Manager) Stop(ctx context.Context, udid string) error {
	name := strings.TrimPrefix(udid, Prefix)
	e, on := running()[name]
	if !on {
		m.drop(udid)
		return nil
	}
	s := m.sdk()
	out, err := s.run(ctx, 15*time.Second, s.adb(), "-s", e.serial, "emu", "kill")
	if err == nil && strings.HasPrefix(strings.TrimSpace(out), "KO") {
		// Its console takes only whoever has the password in the home it was started from. Android needs none.
		_, err = s.run(ctx, 15*time.Second, s.adb(), "-s", e.serial, "shell", "reboot -p")
	}
	if err != nil {
		return err
	}
	// Only one that took the order loses its screen: one that didn't still runs, and whoever watches it goes on
	// seeing it.
	m.drop(udid)
	// It saves a snapshot on the way out, and can't be started again before it is gone.
	for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(300 * time.Millisecond) {
		if _, on := running()[name]; !on {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return errors.New("The emulator is still closing")
}

func (m *Manager) Erase(ctx context.Context, udid string) error {
	m.booting.Lock()
	defer m.booting.Unlock()
	if err := m.Stop(ctx, udid); err != nil {
		return err
	}
	// The port closes a moment before the process lets go of the device's files.
	time.Sleep(2 * time.Second)
	return m.boot(ctx, udid, "-wipe-data")
}

// screenOf is udid's screen, replaced when the emulator was started again since.
func (m *Manager) screenOf(udid string, e emulator) *screen {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.screens[udid]; s != nil {
		if s.emulator == e {
			return s
		}
		s.close()
	}
	s := newScreen(e, m.sdk())
	m.screens[udid] = s
	return s
}

func (m *Manager) drop(udid string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.screens[udid]; s != nil {
		s.close()
		delete(m.screens, udid)
	}
}

// screen finds the started screen of udid, picking up one another pocketd run started.
func (m *Manager) screen(udid string) (*screen, error) {
	e, on := running()[strings.TrimPrefix(udid, Prefix)]
	if !on || e.token == "" {
		return nil, errors.New("This emulator isn't started")
	}
	return m.screenOf(udid, e), nil
}

func (m *Manager) sh(ctx context.Context, udid string, limit time.Duration, command string) (string, error) {
	s, err := m.screen(udid)
	if err != nil {
		return "", err
	}
	return s.shell(ctx, limit, command)
}

func jsonBytes(v any) []byte { b, _ := json.Marshal(v); return b }
