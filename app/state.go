package main

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

type HostingView struct {
	Enabled   bool        `json:"enabled"`
	Port      int         `json:"port"`
	Invite    string      `json:"invite,omitempty"`
	Name      string      `json:"name,omitempty"`
	Addresses []LocalAddr `json:"addresses,omitempty"`
	Error     string      `json:"error,omitempty"`
}

type NetworkView struct {
	Joined   bool               `json:"joined"`
	Address  string             `json:"address"`
	Via      string             `json:"via,omitempty"` // how it's reached: "tailscale" or "lan" (hub_reach.go)
	OK       bool               `json:"ok"`
	Away     bool               `json:"away,omitempty"` // its host hasn't answered for a while (hubAway): what's sent runs here
	Error    string             `json:"error,omitempty"`
	Name     string             `json:"name"`
	Host     string             `json:"host"` // who hosts it (reviews the library)
	IdleMin  int                `json:"verify_idle_min"`
	Admin    bool               `json:"admin"`
	Balance  float64            `json:"balance"`
	Devices  []DeviceView       `json:"devices"`
	Recent   []StepSummary      `json:"recent"`
	Queue    int                `json:"queue"`
	Balances map[string]float64 `json:"balances"`
	Demand   []DemandView       `json:"demand"`
	Library  LibraryStats       `json:"library"`
}

// HelpItem is a way this computer could help with what the network is
// waiting for: connect, share a model it has, or download one that fits.
type HelpItem struct {
	Action  string  `json:"action"` // connect, share, download
	Model   string  `json:"model,omitempty"`
	Title   string  `json:"title"`
	Detail  string  `json:"detail"`
	SizeGB  float64 `json:"size_gb,omitempty"`
	Waiting int     `json:"waiting"`
	Unmet   int     `json:"unmet"`
	AvgWait float64 `json:"avg_wait_s"`
}

type CatalogView struct {
	Items []CatalogItem       `json:"items"`
	Roles []map[string]string `json:"roles"`
}

type DeviceSelf struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Owner string  `json:"owner"`
	Info  SysInfo `json:"info"`
	// Holding is the computer whose layers of a cable pair's model fill its memory now (cable.go).
	Holding string `json:"holding,omitempty"`
}

type SettingsView struct {
	DeviceName             string   `json:"device_name"`
	Owner                  string   `json:"owner"`
	OllamaURL              string   `json:"ollama_url"`
	MaxSlots               int      `json:"max_slots"`
	MaxModelGB             float64  `json:"max_model_gb"`
	Unshared               []string `json:"unshared"`
	AutoStartOllama        bool     `json:"auto_start_ollama"`
	FreeMemoryOnDisconnect bool     `json:"free_memory_on_disconnect"`
	ConnectOnLaunch        bool     `json:"connect_on_launch"`
	AppWindow              bool     `json:"app_window"`
	HostPort               int      `json:"host_port"`
	SetupDone              bool     `json:"setup_done"`
	RunTests               bool     `json:"run_tests"`
	CheckResults           bool     `json:"check_results"`
	AutoHelp               bool     `json:"auto_help"`
	YoursFirst             bool     `json:"yours_first"`
	AutoJoin               bool     `json:"auto_join"`
	PoolAddr               string   `json:"pool_addr"`
	LendPlugins            bool     `json:"lend_plugins"`
	UnsandboxedHeads       bool     `json:"unsandboxed_heads"`
	NoSandbox              string   `json:"no_sandbox,omitempty"` // why this Linux can't hold scripts back
	ReplyMax               int      `json:"reply_max"`            // a chat's longest reply on an Ollama model; 0: up to its window
	SkillsAuto             bool     `json:"skills_auto"`          // skills picked by a message's words, not only by /name
	Orchestrator           bool     `json:"orchestrator"`         // a message may ask for one (orchestra_chat.go)
	WebSearch              WebView  `json:"web_search"`           // whether web search is on, and today's searches

	HeadLending map[string]bool `json:"head_lending"` // each Head installed here: lent with the rest, or kept back
}

type UIState struct {
	Version  string        `json:"version"`
	Built    string        `json:"built,omitempty"` // when this build was made (build_stamp.go)
	Device   DeviceSelf    `json:"device"`
	Ollama   OllamaState   `json:"ollama"`
	Lending  LendingView   `json:"lending"`
	Network  NetworkView   `json:"network"`
	Hosting  HostingView   `json:"hosting"`
	Settings SettingsView  `json:"settings"`
	Asks     []askRow      `json:"asks,omitempty"`     // chats whose model waits for the person's answer (permit.go)
	Commands []commandView `json:"commands,omitempty"` // servers models left running (command_left.go)
	DataDir  string        `json:"data_dir"`
	Profile  DeviceProfile `json:"profile"`
	Catalog  CatalogView   `json:"catalog"`
	Help     []HelpItem    `json:"help"`
	Helper   HelperView    `json:"helper"` // Hydra 1.0, the helper model (helper_share.go)
	// Reminders are the computer tool's to come, and any the system couldn't show (reminders.go).
	Reminders []reminderView `json:"reminders,omitempty"`
	// MadeHeads are the Heads installed here that the Head maker made (it can open them again).
	MadeHeads []string `json:"made_heads"`
	// Engines are this computer's own models outside Ollama (engines.go): only its own chats use them.
	Engines []EngineView `json:"engines"`
	// EnginesSay is what's wrong with engines.json, when something is.
	EnginesSay string `json:"engines_say,omitempty"`
	// What a message's files for an engine can get here first (attach_prep.go).
	AttachTools AttachToolsView `json:"attach_tools"`
	// Timing is the model being timed now (timing.go).
	Timing string `json:"timing,omitempty"`
	// What the drives are doing: making a stripe, copying a model (drives.go).
	DriveJob *DriveJob `json:"drive_job,omitempty"`
	// What a cable pair's setup is copying over the cable: a model, llama.cpp's programs (cable_pair.go).
	CableJob *CableJob `json:"cable_job,omitempty"`
	// The picture and 3D tools game assets are made with, and their installs (asset_tools.go).
	AssetTools []AssetToolView `json:"asset_tools"`
	// Models bigger than this computer's memory, run from its drive: the cards, and those that are here or on their
	// way (bigmodels_view.go).
	BigModels BigModelsView `json:"big_models"`
	BigRows   []BigRow      `json:"big_rows"`
	// The models on their way into Ollama (pulls.go).
	Pulls PullsView `json:"pulls"`
	// Models here that could see pictures but came without their vision file (eyes.go).
	Eyes EyesView `json:"eyes"`
	// Your memory: how many entries a new chat starts with, and what they add to it
	// (tokens). The entries themselves come from GET /api/memory (memory.go).
	MemoryEntries int    `json:"memory_entries"`
	NotesTokens   int    `json:"notes_tokens"`
	MemoryUpdated string `json:"memory_updated,omitempty"` // when it last changed: the page fetches it again then
	// ChatNoteTokens: what Chimera's own system message to an Ollama chat (or one on another
	// computer's model) takes before your notes: the page's context breakdown.
	ChatNoteTokens int `json:"chat_note_tokens"`
	// OllamaTools: the tools a new chat with a model in Ollama here would get, with them on (ollama_tools_chat.go).
	OllamaTools *OllamaToolsView `json:"ollama_tools,omitempty"`
	// Assets: what can be made for games now, and how much is on the shelf (assets.go).
	Assets AssetsView `json:"assets"`
	// Edit3D: whether a chat's 3D models can be edited by hand here, in Chimera3D Studio (edit3d.go).
	Edit3D Edit3DView `json:"edit3d"`
	// Updates: a newer Chimera than some computer here runs, and how it goes (update_api.go).
	Updates UpdatesView `json:"updates"`
}

// AssetsView is what Chimera can make for a game, and which computers would make it.
type AssetsView struct {
	Picture   bool     `json:"picture"`
	Mesh      bool     `json:"mesh"`
	Character bool     `json:"character"`
	Computers []string `json:"computers,omitempty"`
	Shelf     int      `json:"shelf"`
}

type AttachToolsView struct {
	Turntables   bool   `json:"turntables"`              // Blender, in a sandbox
	NoTurntables string `json:"no_turntables,omitempty"` // why not
	Describe     string `json:"describe,omitempty"`      // the vision model that says what pictures show
}

func (a *App) buildState() UIState {
	cfg := a.config()
	ost := a.ollama.State()
	lv, hubOK, hubErr, snap := a.node.view(a.ollama.CanRun())
	if lv.State == "paused" && ost.Status == "running" && ost.Error != "" {
		lv.Reason = ost.Error + ". Lending resumes when it can."
	}
	for _, m := range a.node.lentModels() { // what can run: an engine without Ollama, too
		if m.Engine || a.ollama.CanRun() {
			lv.Shared++
		}
	}
	s := UIState{
		Version: Version,
		Built:   builtWords(),
		Device:  DeviceSelf{ID: cfg.DeviceID, Name: cfg.DeviceName, Owner: cfg.Owner, Info: a.sysInfo(), Holding: a.cable.Holding()},
		Ollama:  ost,
		Lending: lv,
		Hosting: a.hostingView(),
		Settings: SettingsView{
			DeviceName: cfg.DeviceName, Owner: cfg.Owner, OllamaURL: a.ollama.Client().Base,
			MaxSlots: cfg.MaxSlots, MaxModelGB: cfg.MaxModelGB, Unshared: cfg.Unshared,
			AutoStartOllama: cfg.AutoStartOllama, FreeMemoryOnDisconnect: cfg.FreeMemoryOnDisconnect,
			ConnectOnLaunch: cfg.ConnectOnLaunch, AppWindow: cfg.AppWindow, HostPort: cfg.HostPort,
			SetupDone: cfg.SetupDone, RunTests: cfg.RunTests, CheckResults: cfg.CheckResults, AutoHelp: cfg.AutoHelp, YoursFirst: !cfg.YoursLast, AutoJoin: cfg.AutoJoin, PoolAddr: cfg.PoolAddr,
			LendPlugins: cfg.LendPlugins, UnsandboxedHeads: cfg.UnsandboxedHeads, NoSandbox: noSandboxHere(), ReplyMax: cfg.ReplyMax, SkillsAuto: cfg.SkillsAuto, Orchestrator: cfg.Orchestrator && orchestratorTried,
			WebSearch: a.webView(), HeadLending: a.headLending(cfg),
		},
		DataDir:    a.dataDir,
		Asks:       a.gens.asking(),
		Commands:   a.commands.views(),
		Reminders:  a.reminderList().views(time.Now()),
		Profile:    a.profile(),
		Help:       []HelpItem{},
		MadeHeads:  a.tools.MadeHeads(),
		Engines:    a.engines.Views(),
		EnginesSay: a.engines.FileSays(),
		Timing:     a.timing.Now(),
		DriveJob:   a.drives.Job(),
		CableJob:   a.cable.Job(),
		AssetTools: a.assetTools.Views(),
		BigModels:  a.bigs.View(),
		BigRows:    a.bigs.Rows(),
		Pulls:      a.pulls.View(),
		Eyes:       a.eyes.View(a.hubHere() != nil),
		Edit3D:     a.edit3d.View(),
	}
	if f := a.memory.Get(); !f.Updated.IsZero() {
		s.MemoryUpdated = f.Updated.Format(time.RFC3339Nano)
	}
	if mem := a.memory.Active(); len(mem) > 0 {
		s.MemoryEntries, s.NotesTokens = len(mem), notesTokens(ChatNotes{Memory: mem})
	}
	s.ChatNoteTokens = estimateTokens(chatSystemNoteFor(&ChatStart{Version: noteVersion}, a.webOn())) + 64
	s.Ollama.Models, s.Ollama.Known = a.annotate(s.Ollama.Models), a.annotate(s.Ollama.Known)
	s.Ollama.Places = a.ollama.places.view()
	s.OllamaTools = a.ollamaToolsView(slices.Concat(s.Ollama.Models, s.Ollama.Known)) // those of an Ollama still coming up, too
	_, noTurn := a.turntableBlender()
	picture, mesh, character, computers := assetAbilities(a.assetMakers(pluginScope{}))
	s.Assets = AssetsView{Picture: picture, Mesh: mesh && noTurn == "", Character: character, Computers: computers, Shelf: len(a.shelf.List())}
	s.AttachTools = AttachToolsView{Turntables: noTurn == "", NoTurntables: noTurn}
	if m, ok := a.describeModel(); ok {
		s.AttachTools.Describe = m.Name
	}
	items, best := a.catalogFor()
	s.Catalog = CatalogView{Items: items, Roles: rolesSorted(best)}
	if s.Settings.Unshared == nil {
		s.Settings.Unshared = []string{}
	}
	if s.Ollama.Models == nil {
		s.Ollama.Models = []ModelInfo{}
	}
	s.Network = NetworkView{Joined: cfg.Joined(), Address: cfg.HubAddress, Via: hubVia(cfg), OK: hubOK, Away: a.hubAway(), Error: hubErr, Name: cfg.NetworkName,
		Devices: []DeviceView{}, Recent: []StepSummary{}, Balances: map[string]float64{}, Demand: []DemandView{}}
	if snap != nil && cfg.Joined() {
		s.Network.Devices = snap.Devices
		s.Network.Recent = snap.Recent
		s.Network.Queue = snap.Queue
		s.Network.Balances = snap.Balances
		s.Network.Host = snap.Network.Owner
		s.Network.IdleMin = snap.Network.VerifyIdleMin
		s.Network.Admin = snap.Admin
		s.Network.Library = snap.Library
		if snap.Demand != nil {
			s.Network.Demand = snap.Demand
		}
		s.Help = a.helpItems(snap.Demand, s.Ollama.Models, items, lv.State)
		if snap.Network.Name != "" {
			s.Network.Name = snap.Network.Name
		}
		for name, bal := range snap.Balances {
			if sameOwner(name, cfg.Owner) {
				s.Network.Balance = bal
			}
		}
		if s.Network.Devices == nil {
			s.Network.Devices = []DeviceView{}
		}
		if s.Network.Recent == nil {
			s.Network.Recent = []StepSummary{}
		}
	}
	s.Helper = a.helperView(a.ollama.Offered(), snap, cfg.Joined())
	s.Updates = a.updates.view(snap)
	return s
}

// helpItems compares what the network has been waiting for with what this
// computer has or could download, and suggests up to three ways to help.
func (a *App) helpItems(demand []DemandView, models []ModelInfo, catalogItems []CatalogItem, lending string) []HelpItem {
	cfg := a.config()
	out := []HelpItem{}
	seen := map[string]bool{}
	helping := lending == "connected" || lending == "draining"
	for _, d := range demand {
		if d.Unmet == 0 && d.Waiting == 0 && d.AvgWait < 15 {
			continue
		}
		what := "any model"
		if d.Model != "" {
			what = d.Model
		} else if len(d.Caps) > 0 {
			what = "a model with " + strings.Join(d.Caps, " and ")
		}
		var parts []string
		if d.Unmet > 0 {
			parts = append(parts, plural(d.Unmet, "request")+" found no device in the last hour")
		}
		if d.Waiting > 0 {
			parts = append(parts, fmt.Sprintf("%d waiting now", d.Waiting))
		}
		if d.AvgWait >= 15 {
			parts = append(parts, fmt.Sprintf("waits average %.0fs", d.AvgWait))
		}
		item := HelpItem{Waiting: d.Waiting, Unmet: d.Unmet, AvgWait: d.AvgWait, Detail: "People asked for " + what + ": " + strings.Join(parts, ", ") + "."}

		// A model already here that would do?
		var have *ModelInfo
		for i, m := range models {
			if !m.ForChat() || d.Model == "" && !autoPick(m) || m.Fits == "too_big" {
				continue
			}
			if d.Model != "" && normModel(m.Name) != normModel(d.Model) {
				continue
			}
			ok := true
			for _, c := range d.Caps {
				if !m.HasCap(c) {
					ok = false
				}
			}
			if ok {
				have = &models[i]
				break
			}
		}
		switch {
		case have != nil && (cfg.IsUnshared(have.Name) || have.OverLimit):
			item.Action, item.Model = "share", have.Name
			item.Title = "Share " + have.Name + " to help"
		case have != nil && !helping:
			item.Action, item.Model = "connect", have.Name
			item.Title = "Connect: you have " + have.Name
		case have != nil:
			continue // already helping with it
		default:
			pick := -1
			for i, c := range catalogItems {
				if c.Installed || (c.Fit != "comfortable" && c.Fit != "tight") || c.OverLimit {
					continue
				}
				if d.Model != "" && normModel(c.Tag) != normModel(d.Model) {
					continue
				}
				ok := true
				for _, cp := range d.Caps {
					if !contains(c.Caps, cp) {
						ok = false
					}
				}
				if !ok || contains(c.Caps, "embedding") || contains(c.Caps, "image") {
					continue
				}
				if pick < 0 || (c.Fit == "comfortable" && catalogItems[pick].Fit != "comfortable") ||
					(c.Fit == catalogItems[pick].Fit && c.ParamsB > catalogItems[pick].ParamsB) {
					pick = i
				}
			}
			if pick < 0 {
				continue
			}
			c := catalogItems[pick]
			item.Action, item.Model, item.SizeGB = "download", c.Tag, c.SizeGB
			item.Title = fmt.Sprintf("Download %s (%.0f GB) to help", c.Label, c.SizeGB)
		}
		if seen[item.Action+item.Model] {
			continue
		}
		seen[item.Action+item.Model] = true
		out = append(out, item)
		if len(out) == 3 {
			break
		}
	}
	return out
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}
