// Package android shows and drives this machine's Android emulators. Each runs without a window of its own: its screen
// comes from the emulator's gRPC and is served as the page in internal/sim reads an iOS one, and adb does the rest.
package android

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"pocketd/internal/terminal"
)

// sdk is where Android's tools are, and where its virtual devices are kept.
type sdk struct {
	root string
	avds []string
}

func getenv(env []string, key string) string {
	v := ""
	for _, kv := range env {
		if k, val, ok := strings.Cut(kv, "="); ok && (k == key || runtime.GOOS == "windows" && strings.EqualFold(k, key)) {
			v = val
		}
	}
	return v
}

func exe(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

func (s sdk) adb() string      { return filepath.Join(s.root, "platform-tools", exe("adb")) }
func (s sdk) emulator() string { return filepath.Join(s.root, "emulator", exe("emulator")) }

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

// find looks where the environment says the SDK is, then where Android Studio and the package managers put it. An SDK
// with both the emulator and adb wins; failing that, one with an emulator wins over one without.
func find(env []string, home string) sdk {
	roots := []string{getenv(env, "ANDROID_HOME"), getenv(env, "ANDROID_SDK_ROOT")}
	switch runtime.GOOS {
	case "darwin":
		roots = append(roots, filepath.Join(home, "Library/Android/sdk"), "/opt/homebrew/share/android-commandlinetools", "/usr/local/share/android-commandlinetools")
	case "windows":
		roots = append(roots, filepath.Join(cmp.Or(getenv(env, "LOCALAPPDATA"), filepath.Join(home, "AppData", "Local")), "Android", "Sdk"))
	default:
		roots = append(roots, filepath.Join(home, "Android/Sdk"), "/opt/android-sdk", "/usr/lib/android-sdk")
	}
	// A tool on PATH is often a link into the SDK it came with.
	for _, tool := range []string{"emulator", "adb"} {
		if bin, err := terminal.LookPath(tool, env); err == nil {
			if real, err := filepath.EvalSymlinks(bin); err == nil {
				roots = append(roots, filepath.Dir(filepath.Dir(real)))
			}
		}
	}
	return sdk{root: pick(roots), avds: avdHomes(env, home)}
}

// pick is the first of roots with both the emulator and adb, else the first with an emulator, else the first with adb.
func pick(roots []string) string {
	// A root that lacks a tool is kept only for when no later one has both.
	emulatorOnly, adbOnly := "", ""
	for _, r := range roots {
		if r == "" {
			continue
		}
		at := sdk{root: r}
		hasEmulator, hasADB := exists(at.emulator()), exists(at.adb())
		switch {
		case hasEmulator && hasADB:
			return r
		case hasEmulator && emulatorOnly == "":
			emulatorOnly = r
		case hasADB && adbOnly == "":
			adbOnly = r
		}
	}
	return cmp.Or(emulatorOnly, adbOnly)
}

// avdHomes is where the emulator looks for virtual devices, the one it would make them in first.
func avdHomes(env []string, home string) []string {
	var out []string
	add := func(dir string, rest ...string) {
		if dir == "" {
			return
		}
		// The order is the emulator's, so a home named twice keeps its first place.
		if at := filepath.Join(append([]string{dir}, rest...)...); !slices.Contains(out, at) {
			out = append(out, at)
		}
	}
	add(getenv(env, "ANDROID_AVD_HOME"))
	add(getenv(env, "ANDROID_USER_HOME"), "avd")
	add(getenv(env, "ANDROID_EMULATOR_HOME"), "avd")
	add(home, ".android", "avd")
	if runtime.GOOS == "linux" {
		add(cmp.Or(getenv(env, "XDG_CONFIG_HOME"), filepath.Join(home, ".config")), ".android", "avd")
	}
	return out
}

type avd struct {
	// name is the emulator's -avd; title is what the user called it.
	name, title, os string
	// home is the directory the emulator must be told to find it in.
	home string
}

// avds lists the virtual devices whose files are there. An .ini left behind by a deleted device or an unmounted disk
// would only fail to boot.
func (s sdk) list() []avd {
	var out []avd
	for _, home := range s.avds {
		inis, _ := filepath.Glob(filepath.Join(home, "*.ini"))
		for _, path := range inis {
			name := strings.TrimSuffix(filepath.Base(path), ".ini")
			if !avdName.MatchString(name) || slices.ContainsFunc(out, func(a avd) bool { return a.name == name }) {
				continue
			}
			ini := readINI(path)
			config := readINI(filepath.Join(ini["path"], "config.ini"))
			if len(config) == 0 {
				continue
			}
			title := config["avd.ini.displayname"]
			if title == "" {
				title = strings.ReplaceAll(name, "_", " ")
			}
			out = append(out, avd{name: name, title: title, os: release(cmp.Or(ini["target"], config["image.sysdir.1"])), home: home})
		}
	}
	return out
}

var (
	avdName  = regexp.MustCompile(`^[A-Za-z0-9._][A-Za-z0-9._-]{0,99}$`)
	apiLevel = regexp.MustCompile(`android-(\d+)`)
)

func readINI(path string) map[string]string {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	out := map[string]string{}
	for line := range strings.Lines(string(b)) {
		if k, v, ok := strings.Cut(line, "="); ok {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out
}

// release is the Android a target such as "android-36" names, as the user knows it.
func release(target string) string {
	m := apiLevel.FindStringSubmatch(target)
	if m == nil {
		return "Android"
	}
	api, _ := strconv.Atoi(m[1])
	// Since 13 each release is one API level on, after 12L took 32.
	if api >= 33 {
		return fmt.Sprintf("Android %d", api-20)
	}
	if v, ok := map[int]string{32: "12L", 31: "12", 30: "11", 29: "10", 28: "9", 27: "8.1", 26: "8"}[api]; ok {
		return "Android " + v
	}
	return fmt.Sprintf("Android API %d", api)
}

// sysImage is an installed system image: what a new device boots.
type sysImage struct {
	dir string // below the SDK, with a final separator, as config.ini wants it
	api int
	tag string
	abi string
}

// images lists the phone images this machine's processor runs, the best for a new device first.
func (s sdk) images() []sysImage {
	abi := map[string]string{"amd64": "x86_64", "arm64": "arm64-v8a"}[runtime.GOARCH]
	var out []sysImage
	found, _ := filepath.Glob(filepath.Join(s.root, "system-images", "*", "*", abi))
	for _, dir := range found {
		rel, err := filepath.Rel(s.root, dir)
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if err != nil || len(parts) != 4 || !exists(filepath.Join(dir, "system.img")) {
			continue
		}
		m, tag := apiLevel.FindStringSubmatch(parts[1]), parts[2]
		// A watch, a TV or a car boots, but is no phone.
		if m == nil || tag != "default" && !strings.HasPrefix(tag, "google_apis") && !strings.HasPrefix(tag, "aosp") {
			continue
		}
		api, _ := strconv.Atoi(m[1])
		out = append(out, sysImage{dir: strings.Join(parts, "/") + "/", api: api, tag: tag, abi: abi})
	}
	slices.SortStableFunc(out, func(a, b sysImage) int { return cmp.Compare(b.api, a.api) })
	return out
}

// madePrefix starts the name of every emulator Zoes made.
const madePrefix = "Zoes_"

// create writes a Pixel 9 on the newest image. avdmanager would, but it needs a Java that an SDK doesn't bring.
func (s sdk) create() (avd, error) {
	images := s.images()
	if len(images) == 0 {
		return avd{}, errors.New("No Android system image is installed")
	}
	img := images[0]
	home := s.avds[0]
	if err := os.MkdirAll(home, 0o755); err != nil {
		return avd{}, err
	}
	name, title, dir := "", "", ""
	for n := 1; ; n++ {
		name, title = madePrefix+"Pixel_9", "Pixel 9"
		if n > 1 {
			name, title = fmt.Sprintf("%s_%d", name, n), fmt.Sprintf("%s (%d)", title, n)
		}
		if exists(filepath.Join(home, name+".ini")) {
			continue
		}
		// Making the directory is what takes the name, so two devices made at once can't both have it.
		dir = filepath.Join(home, name+".avd")
		err := os.Mkdir(dir, 0o755)
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrExist) {
			return avd{}, err
		}
	}
	arch := map[string]string{"x86_64": "x86_64", "arm64-v8a": "arm64"}[img.abi]
	play := map[bool]string{true: "yes", false: "no"}[strings.Contains(img.tag, "playstore")]
	config := strings.Join([]string{
		"avd.ini.encoding=UTF-8", "AvdId=" + name, "avd.ini.displayname=" + title, "PlayStore.enabled=" + play,
		"abi.type=" + img.abi, "hw.cpu.arch=" + arch, "hw.cpu.ncore=4", "hw.ramSize=2048", "vm.heapSize=256",
		"image.sysdir.1=" + img.dir, "tag.id=" + img.tag, "hw.device.manufacturer=Google", "hw.device.name=pixel_9",
		"hw.lcd.width=1080", "hw.lcd.height=2424", "hw.lcd.density=420", "hw.initialOrientation=portrait",
		"hw.keyboard=yes", "hw.mainKeys=no", "hw.gpu.enabled=yes", "hw.gpu.mode=auto", "hw.sensors.orientation=yes",
		"hw.accelerometer=yes", "disk.dataPartition.size=6G", "fastboot.forceFastBoot=yes", "",
	}, "\n")
	target := fmt.Sprintf("android-%d", img.api)
	ini := fmt.Sprintf("avd.ini.encoding=UTF-8\npath=%s\npath.rel=avd/%s.avd\ntarget=%s\n", dir, name, target)
	err := os.WriteFile(filepath.Join(dir, "config.ini"), []byte(config), 0o644)
	if err == nil {
		if err = os.WriteFile(filepath.Join(home, name+".ini"), []byte(ini), 0o644); err != nil {
			os.Remove(filepath.Join(home, name+".ini"))
		}
	}
	if err != nil {
		// Half a device left behind would keep its name from the next one.
		os.RemoveAll(dir)
		return avd{}, err
	}
	return avd{name: name, title: title, os: release(target), home: home}, nil
}
