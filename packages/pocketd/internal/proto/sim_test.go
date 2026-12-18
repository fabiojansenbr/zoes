package proto

var simServerGolden = map[string]any{
	"sim_opened": NewSimOpened("sim-1", "http://127.0.0.1:4618/sim/2f775a7596c3d1e0b84a9f6e5d2c1b0a/"),
	"sim_show":   NewSimShow("a1", "mac-mini", "3C2B104F-3658-442F-A9C8-32F374883857"),
}
