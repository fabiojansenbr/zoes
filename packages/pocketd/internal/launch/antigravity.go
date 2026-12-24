package launch

type antigravity struct{ specCLI }

// login prints a link and waits for the code its page gives, which works on a host whose browser is elsewhere.
func (antigravity) login(exe string) []string { return []string{exe, "login", "--no-browser"} }

func (antigravity) logout(exe string) []string { return []string{exe, "logout"} }
