package cloud

import "testing"

func TestTheOSNameIsReadFromWhatTheSystemPrints(t *testing.T) {
	for name, c := range map[string]struct{ got, want string }{
		"macOS":             {macOSName("15.1\n"), "macOS 15.1"},
		"macOS, no version": {macOSName(" \n"), ""},
		"Ubuntu":            {linuxName("NAME=\"Ubuntu\"\nVERSION_ID=\"24.04\"\nPRETTY_NAME=\"Ubuntu 24.04.1 LTS\"\n"), "Ubuntu 24.04"},
		"unquoted":          {linuxName("NAME=Arch Linux\nID=arch\n"), "Arch Linux"},
		"single quotes":     {linuxName("NAME='Alpine Linux'\nVERSION_ID=3.20.3\n"), "Alpine Linux 3.20.3"},
		"no name":           {linuxName("VERSION_ID=\"1\"\n"), ""},
		"empty":             {linuxName(""), ""},
		"Windows 11":        {windowsName("Microsoft Windows [Version 10.0.22631.4460]"), "Windows 11"},
		"Windows 10":        {windowsName("Microsoft Windows [Version 10.0.19045.5011]"), "Windows 10"},
		"Windows, garbled":  {windowsName("hello"), ""},
	} {
		if c.got != c.want {
			t.Errorf("%s: got %q, want %q", name, c.got, c.want)
		}
	}
}
