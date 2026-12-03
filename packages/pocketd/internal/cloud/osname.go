package cloud

import (
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// SystemOS names this machine's system as "macOS 15.1", "Ubuntu 24.04" or "Windows 11", and is "" when it can't tell.
func SystemOS() string {
	switch runtime.GOOS {
	case "darwin":
		out, _ := exec.Command("sw_vers", "-productVersion").Output()
		return macOSName(string(out))
	case "linux":
		raw, _ := os.ReadFile("/etc/os-release")
		return linuxName(string(raw))
	case "windows":
		out, _ := exec.Command("cmd", "/c", "ver").Output()
		return windowsName(string(out))
	}
	return ""
}

func macOSName(productVersion string) string {
	if v := strings.TrimSpace(productVersion); v != "" {
		return "macOS " + v
	}
	return ""
}

func linuxName(osRelease string) string {
	var name, version string
	for _, line := range strings.Split(osRelease, "\n") {
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		val = strings.Trim(strings.TrimSpace(val), `"'`)
		switch key {
		case "NAME":
			name = val
		case "VERSION_ID":
			version = val
		}
	}
	if name == "" {
		return ""
	}
	return strings.TrimSpace(name + " " + version)
}

var windowsVer = regexp.MustCompile(`Version (\d+)\.\d+\.(\d+)`)

// windowsName reads `ver`'s output. Windows 11 still reports major version 10, and is told apart by its build number.
func windowsName(ver string) string {
	m := windowsVer.FindStringSubmatch(ver)
	if m == nil {
		return ""
	}
	if build, _ := strconv.Atoi(m[2]); m[1] == "10" && build >= 22000 {
		return "Windows 11"
	}
	return "Windows " + m[1]
}
