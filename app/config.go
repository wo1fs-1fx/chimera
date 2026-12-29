package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Config is everything Chimera remembers about this computer.
type Config struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Owner      string `json:"owner"`
	OllamaURL  string `json:"ollama_url"`

	// Network membership (set when you join or host).
	HubAddress  string `json:"hub_address"`
	Invite      string `json:"invite"`
	Token       string `json:"token"`
	NetworkName string `json:"network_name"`

	// The network's hub: its id (from joining, then each heartbeat) and every way to reach
	// it, as it says (its Tailscale and home-network addresses). A computer uses these to
	// find its network again when the address it uses stops answering, and to move to the
	// Tailscale one (hub_reach.go). Cleared with the membership.
	HubID    string    `json:"hub_id,omitempty"`
	HubAddrs []HubAddr `json:"hub_addrs,omitempty"`

	// A hub everyone joins automatically from any network (e.g. the Studio over
	// Tailscale). When set, the app auto-joins it on launch. Overrides nothing
	// once you've joined a network manually; a computer in a network also looks
	// for its hub here when the address it uses stops answering (hub_reach.go).
	PoolAddr string `json:"pool_addr"`

	// Hosting a hub on this computer.
	Hosting  bool `json:"hosting"`
	HostPort int  `json:"host_port"`

	// Lending limits.
	MaxSlots               int      `json:"max_slots"`
	MaxModelGB             float64  `json:"max_model_gb"`
	Unshared               []string `json:"unshared"`
	AutoStartOllama        bool     `json:"auto_start_ollama"`
	OllamaPlaces           int      `json:"ollama_places,omitempty"` // so many answers at once Chimera sees to it that Ollama's own app gives, 0: it doesn't (ollama_places.go)
	FreeMemoryOnDisconnect bool     `json:"free_memory_on_disconnect"`
	ConnectOnLaunch        bool     `json:"connect_on_launch"`
	AppWindow              bool     `json:"app_window"`
	RunTests               bool     `json:"run_tests"` // test-run library scripts here (host's devices only)
	AutoHelp               bool     `json:"auto_help"` // let my devices auto-connect to help my long tasks
	AutoHelpInit           bool     `json:"auto_help_init"`
	YoursLast              bool     `json:"yours_last,omitempty"` // the network's work here doesn't give way to this computer's own programs (yours.go)
	CheckResults           bool     `json:"check_results"`        // run a looping long task's Blender/Python result here, sandboxed, to check it
	CheckResultsInit       bool     `json:"check_results_init"`
	AutoJoin               bool     `json:"auto_join"`         // when hosting, let devices on this Wi-Fi join without a code
	LendPlugins            bool     `json:"lend_plugins"`      // let the network run the plugins installed here
	UnsandboxedHeads       bool     `json:"unsandboxed_heads"` // Windows: run Heads with no sandbox (owner's explicit choice)
	PluginsInit            bool     `json:"plugins_init"`
	DefaultsApplied        bool     `json:"defaults_applied"`
	SetupDone              bool     `json:"setup_done"`

	// ReplyMax caps a chat's reply on an Ollama model, thinking included (num_predict);
	// 0 lets it go on until its window is full (chat_think.go).
	ReplyMax int `json:"reply_max,omitempty"`

	// SkillsAuto lets Chimera pick a skill for a chat by the message's words, as it did
	// until Dec 2 (skills_pick.go). Off, the default since then: a skill goes only when the
	// message calls it with /name, and the page suggests one whose words fit.
	SkillsAuto bool `json:"skills_auto,omitempty"`
	// Orchestrator lets a message ask for an orchestrator: the model that answers has pieces made by the other
	// computers, Heads and tools first, then builds from them (orchestra_chat.go). Off until it's switched on.
	Orchestrator bool `json:"orchestrator,omitempty"`

	// WebOff switches web search off (websearch.go): engines' web_search and read_url, and
	// chats' Web switch. On by default: Chimera searches DuckDuckGo itself, with no key. (The
	// Ollama key web search used for a few hours on Dec 2 has no field: the save every start
	// makes leaves it out of the file.)
	WebOff bool `json:"web_off,omitempty"`

	// UpdatesOff: this computer takes no newer Chimera from its network (update.go).
	UpdatesOff bool `json:"updates_off,omitempty"`

	// PhoneOn lets paired phones on this network use Chimera (phone.go), on PhonePort
	// (0: phonePortDefault, 7477). Off by default: it's a listener on every address.
	PhoneOn   bool `json:"phone_on,omitempty"`
	PhonePort int  `json:"phone_port,omitempty"`

	// HeadLending: the owner's choice for single Heads, by ID: lent with the rest (true) or
	// kept to their own devices (false). A Head missing here follows its plugin.json ("lend":
	// false keeps it back until it's switched on). LendPlugins off lends none of them.
	HeadLending map[string]bool `json:"head_lending,omitempty"`
}

func (c Config) Joined() bool { return c.HubAddress != "" && c.Token != "" }

// leaveNet forgets the network this computer was in: its address, token, invite, name,
// and the hub's id and addresses.
func (c *Config) leaveNet() {
	c.HubAddress, c.Token, c.Invite, c.NetworkName = "", "", "", ""
	c.HubID, c.HubAddrs = "", nil
}

func (c Config) IsUnshared(model string) bool {
	for _, m := range c.Unshared {
		if normModel(m) == normModel(model) {
			return true
		}
	}
	return false
}

func configPath(dir string) string { return filepath.Join(dir, "config.json") }

func loadConfig(dir string) Config {
	var c Config
	if !readOrLast(configPath(dir), &c) {
		c.MaxSlots = 1
		c.AutoStartOllama = true
		c.FreeMemoryOnDisconnect = true
		c.AppWindow = true
	}
	if c.DeviceID == "" {
		c.DeviceID = randomID(8)
	}
	if c.DeviceName == "" {
		c.DeviceName = friendlyComputerName()
	}
	if c.MaxSlots < 1 {
		c.MaxSlots = 1
	}
	if c.HostPort == 0 {
		c.HostPort = defaultHubPort
	}
	if !c.PluginsInit { // lending plugins is on by default, like lending models
		c.LendPlugins = true
		c.PluginsInit = true
	}
	if !c.AutoHelpInit { // default on, once, for new and existing installs
		c.AutoHelp = true
		c.AutoJoin = true
		c.ConnectOnLaunch = true // join the pool and start lending when opened
		c.AutoHelpInit = true
	}
	if !c.CheckResultsInit { // default on, once, for new and existing installs
		c.CheckResults = true
		c.CheckResultsInit = true
	}
	return c
}

// defaultPoolAddr is a hub baked into the build that every device joins
// automatically (e.g. the Studio's Tailscale address). Empty = none; set it
// here or per-device in Settings → Network → Pool address.
var defaultPoolAddr = ""

func (c Config) pool() string {
	if a := strings.TrimSpace(c.PoolAddr); a != "" {
		return a
	}
	return strings.TrimSpace(defaultPoolAddr)
}

func saveConfig(dir string, c Config) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err = writeFileAtomic(configPath(dir), b); err == nil {
		toDisk(configPath(dir))
	}
	return err
}

func friendlyComputerName() string {
	if runtime.GOOS == "darwin" {
		if n := runOut(2e9, "scutil", "--get", "ComputerName"); n != "" {
			return n
		}
	}
	h, _ := os.Hostname()
	h = strings.TrimSuffix(h, ".local")
	h = strings.TrimSuffix(h, ".lan")
	if h == "" {
		h = "My computer"
	}
	return h
}
