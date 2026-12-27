// Chimera: share idle GPUs with friends through Ollama.
//
// One binary does everything: the local interface (served on 127.0.0.1),
// the device agent that lends this computer's Ollama models, and, when you
// host a network, the hub that the other devices connect to.
package main

import (
	"context"
	"embed"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const Version = "1.4.0"

const (
	defaultUIPort  = 7470
	defaultHubPort = 7480
)

//go:embed web
var webFS embed.FS

func main() {
	// macOS Finder used to pass -psn_X_Y to app bundles; ignore it.
	var args []string
	for _, a := range os.Args[1:] {
		if !strings.HasPrefix(a, "-psn_") {
			args = append(args, a)
		}
	}
	// chimera pool ...: the ChimeraGPU test ground's tools (pool.go)
	if len(args) > 0 && args[0] == "pool" {
		os.Exit(runPoolCLI(args[1:]))
	}
	// chimera vmc ...: the visual memory for long visual work (vmc_cli.go)
	if len(args) > 0 && args[0] == "vmc" {
		os.Exit(runVMCCLI(args[1:], os.Stdout, os.Stderr))
	}
	// chimera --add-update, --update-key, --finish-update ...: updates of Chimera itself (update_cli.go)
	if code, ok := runUpdateCLI(args, os.Stdout, os.Stderr); ok {
		os.Exit(code)
	}
	// chimera --in-fence ...: the inner side of a command's fence on Linux (command_net.go)
	if len(args) > 0 && args[0] == "--in-fence" {
		os.Exit(runInFence(args[1:]))
	}
	flags := flag.NewFlagSet("chimera", flag.ExitOnError)
	updateFlags(flags)
	uiPort := flags.Int("ui-port", defaultUIPort, "port for the local interface (127.0.0.1 only)")
	dataDir := flags.String("data-dir", "", "folder for settings, chats and logs")
	noOpen := flags.Bool("no-open", false, "don't open the interface on start")
	hubOnly := flags.Bool("hub-only", false, "run only a network hub, with no interface")
	hubPort := flags.Int("hub-port", 0, fmt.Sprintf("port for hosting a hub (default %d)", defaultHubPort))
	ollamaURL := flags.String("ollama", "", "Ollama address (default $OLLAMA_HOST or http://127.0.0.1:11434); with it, Chimera never starts an Ollama of its own")
	showVersion := flags.Bool("version", false, "print the version and exit")
	pluginTest := flags.String("plugin-test", "", "run the plugin in this folder once, the way the network does (input JSON on stdin), and exit")
	pluginOut := flags.String("plugin-out", "", "with --plugin-test: where to save the files it makes (default ./plugin-test-out)")
	checkResult := flags.String("check-result", "", "check a long task's result (a reply .md or a .py script) the way looping mode does, print the verdict as JSON, and exit")
	blenderNames := flags.Bool("blender-names", false, "print the Blender names long tasks' workers get, and quit")
	workerRequest := flags.Bool("hydra-worker-request", false, "read a step as JSON on stdin, print the request a worker gets under the sub-agent contract, and exit")
	assemble := flags.Bool("hydra-assemble", false, "read a plan and its pieces as JSON on stdin, print what joining them under the sub-agent contract gives, and exit")
	planReq := flags.Bool("hydra-plan-request", false, "read a task as JSON on stdin, print the request a long task's planner gets, and exit")
	reviewReq := flags.Bool("hydra-review-request", false, "read a task and its result as JSON on stdin, print the request the looping reviewer gets, and exit")
	orchestrator := flags.Bool("orchestrator", false, "for the programs in orchestrator/: read JSON objects on stdin, a line each (ask, plan, check, run, example, requests), answer each with a line, and exit; with --ollama, a model there that sees looks at what was made")
	readReply := flags.Bool("hydra-read-reply", false, "read a planner's or reviewer's reply as JSON on stdin, print what a long task makes of it, and exit")
	checkGoal := flags.String("check-goal", "", "with --check-result: the task's goal (a Blender version named there is taken into account)")
	drivesList := flags.Bool("drives", false, "print the drives and stripes the Models page shows, as JSON, and quit (it changes nothing)")
	turntable := flags.String("turntable", "", "render a turntable of a 3D model (glTF, OBJ, FBX, STL or PLY) beside it, as a chat does for an engine, print what was made as JSON, and exit")
	checkSkill := flags.String("check-skill", "", "test a skill's folder the way Chimera does before offering it (its pages in a hidden Chrome, with their tests), print what happened, and exit")
	playPageFlag := flags.String("play-page", "", "play a page (an .html file, or a reply saved as Markdown) the way Chimera plays the page in a chat's reply, print what broke, and exit")
	walkSiteFlag := flags.String("walk-site", "", "walk through a folder's pages (or one page) the way a model's check_site does, print what's wrong with them, and exit")
	checkModel := flags.String("check-model", "", "look over a 3D model (a .glb) the way Chimera does before a game gets it: whether its skin follows the right bones as it moves and, with --drawing, which way up it stands; print what's off, and exit")
	drawing := flags.String("drawing", "", "with --check-model: the picture the model was made from")
	tryApp := flags.String("try-app", "", "call an app's tool once as a model does, with its questions in the terminal, and exit: an app's id or a folder with a card.json, then the call's JSON; new files go in the folder you're in")
	shellKind := flags.String("shell", "", "for Chimera's own window program: it starts this one with its standard input and output held, and is told where the interface is (shell.go)")
	again := flags.Bool("again", false, "with --shell: this start takes the place of one that stopped by itself, and goes on as it was")
	_ = flags.Parse(args)

	if *showVersion {
		if b := builtWords(); b != "" {
			fmt.Println("chimera", Version, "built", b)
		} else {
			fmt.Println("chimera", Version)
		}
		return
	}

	if *checkSkill != "" {
		os.Exit(runSkillCheckCLI(*checkSkill))
	}
	if *playPageFlag != "" {
		os.Exit(runPlayPageCLI(*playPageFlag))
	}
	if *walkSiteFlag != "" {
		os.Exit(runWalkSiteCLI(*walkSiteFlag))
	}
	if *checkModel != "" {
		os.Exit(runCheckModelCLI(*checkModel, *drawing))
	}

	if *blenderNames {
		os.Exit(runBlenderNames())
	}

	if *workerRequest {
		os.Exit(runWorkerRequest(os.Stdin, os.Stdout))
	}

	if *assemble {
		os.Exit(runAssemble(os.Stdin, os.Stdout))
	}

	if *planReq {
		os.Exit(runPlanRequest(os.Stdin, os.Stdout))
	}

	if *reviewReq {
		os.Exit(runReviewRequest(os.Stdin, os.Stdout))
	}

	if *readReply {
		os.Exit(runReadReply(os.Stdin, os.Stdout))
	}

	if *orchestrator {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		code := runOrchestratorCLI(ctx, os.Stdin, os.Stdout, *ollamaURL)
		stop()
		os.Exit(code)
	}

	dir := *dataDir
	if dir == "" {
		dir = defaultDataDir()
	}
	line := stdShellLine(*shellKind)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		line.say(stuckSays(dir, fmt.Errorf("its data folder couldn't be made (%w)", err))) // nobody sees standard error there
		fmt.Fprintln(os.Stderr, "cannot create data folder:", err)
		os.Exit(1)
	}
	if *pluginTest != "" {
		os.Exit(runPluginTest(dir, *pluginTest, *pluginOut))
	}
	if *checkResult != "" {
		os.Exit(runCheckResult(dir, *checkResult, *checkGoal))
	}
	if *turntable != "" {
		os.Exit(runTurntableCLI(dir, *turntable))
	}
	if *tryApp != "" {
		os.Exit(runTryAppCLI(dir, *tryApp, flags.Args()))
	}
	if *drivesList {
		os.Exit(runDrivesCLI(dir))
	}
	setupLogging(dir, line == nil)
	log.Printf("Chimera %s starting (data folder: %s)", Version, dir)

	if *hubOnly {
		runHubOnly(dir, *hubPort)
		return
	}
	if line == nil && !*noOpen {
		// In the Mac app, its window program is what opens; it starts this one again, with the line.
		if openMacApp(args) {
			return
		}
		// A program on its own, on a Mac: the process Launch Services started hands over to a detached
		// copy of itself and exits, so that opening Chimera again brings its window back (see
		// handOverOnMac). Terminal use with --no-open stays in the foreground.
		if handOverOnMac(args) {
			return
		}
	}

	takeUpUpdate(dir, line != nil)

	// Only one Chimera per data folder (instance.go). If an older build is running on it, ask it to
	// quit and take its place: Chimera lives in the background, so otherwise an update never takes
	// effect and opening the new app would just bring up the old one's window. Same or newer: show it.
	var ask func(runningCopy, []string) string
	if line != nil {
		ask = line.askReplace
	}
	placed := line.untilPlace() // hangs.go
	place, other, err := claimFolder(dir, *uiPort, ask)
	placed()
	if other != nil {
		if err != nil {
			log.Printf("%v; opening it instead", err)
		} else {
			log.Printf("%s is already running on port %d, opening it", other.name(), other.Port)
		}
		if line != nil {
			m := shellSays{Type: "other", Port: other.Port, PID: other.PID, Version: other.Version, Built: other.Built, Name: other.name(), Shell: other.Shell}
			if err != nil {
				m.Text = sentence(err.Error())
			}
			line.say(m)
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		var shown struct {
			Shown bool `json:"shown"`
		}
		click := map[string]string{"token": clickToken()}
		if localCall(ctx, other.Port, http.MethodPost, "/api/show", click, &shown) != nil || !shown.Shown {
			openChimera(dir, other.Port, loadConfig(dir).AppWindow)
		}
		return
	}
	if err != nil {
		line.say(stuckSays(dir, err)) // hangs.go
		log.Fatal(err)
	}
	defer place.unlock()
	resume := takeResume(dir)
	if *again {
		if r := resumeAfterCrash(dir); r != nil {
			resume = r
			log.Printf("The last Chimera stopped by itself; going on as it was (lending: %v)", r.Lending)
		}
	}

	port := place.port
	app := NewApp(dir, port, *hubPort, *ollamaURL)
	app.shell, app.resume, app.holdsFolder = line, resume, true
	app.Start()

	// From before anybody can see that it's there: whoever does may ask it to end.
	sig := make(chan os.Signal, 2)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	if !signal.Ignored(syscall.SIGHUP) { // else it was started with nohup, to go on when its terminal closes
		signal.Notify(sig, syscall.SIGHUP)
	}
	srv := &http.Server{Handler: app.routes(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := srv.Serve(place.ln); err != nil && err != http.ErrServerClosed {
			log.Fatalf("interface server: %v", err)
		}
	}()
	url := fmt.Sprintf("http://127.0.0.1:%d/", port)
	log.Printf("Interface ready at %s", url)
	app.noteRunning()
	go app.followShell()
	go app.putDesktopEntry(false) // on Linux: its entry among the apps (linux_desktop.go)
	switch {
	case line != nil:
		ready := shellSays{Type: "ready", Port: port, PID: os.Getpid(), Version: Version, Built: builtWords()}
		if resume != nil {
			ready.Hidden, ready.Behind, ready.Full = resume.Hidden, resume.Behind, resume.Full
		}
		ready.Beside = app.takeBeside(resume != nil && resume.Why == "update")
		line.say(ready)
	case !*noOpen && (resume == nil || resume.Why != "update"): // after an update the window it had is still there
		go func() {
			time.Sleep(300 * time.Millisecond)
			openChimera(dir, port, app.config().AppWindow)
		}()
	}

	select {
	case <-sig:
		app.QuitFor("signal")
	case <-app.quit:
	}
	log.Printf("Shutting down")
	app.noteEnded(app.quitWhy)
	line.say(shellSays{Type: "quitting", Why: app.quitWhy})
	defer endAfter(stopLimit)() // hangs.go
	app.Shutdown()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}

func defaultDataDir() string {
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		home, _ := os.UserHomeDir()
		base = home
	}
	return filepath.Join(base, "Chimera")
}

// setupLogging writes the log to chimera.log, and to standard output too unless that's the line to
// the window program (shell.go).
func setupLogging(dir string, stdout bool) {
	path := filepath.Join(dir, "chimera.log")
	if fi, err := os.Stat(path); err == nil && fi.Size() > 5<<20 {
		_ = os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	log.SetFlags(log.LstdFlags)
	_ = debug.SetCrashOutput(f, debug.CrashOptions{}) // a crash leaves its reason in the log, wherever stderr goes
	if !stdout {
		log.SetOutput(f)
		return
	}
	// File first: on Windows GUI builds stdout is invalid and MultiWriter
	// stops at the first writer that fails.
	log.SetOutput(io.MultiWriter(f, os.Stdout))
}

// openMacApp opens the Mac app this program is part of, for someone who started the program itself
// (`Chimera.app/Contents/MacOS/chimera` in a terminal, say): its window program then starts it again.
// False when it isn't in such an app.
func openMacApp(args []string) bool {
	if runtime.GOOS != "darwin" || os.Getenv("CHIMERA_NO_DAEMON") != "" {
		return false
	}
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	bundle, ok := macAppOf(realDir(exe))
	if !ok {
		return false
	}
	open := []string{bundle}
	if len(args) > 0 {
		open = append([]string{"-n", bundle, "--args"}, fullDataDir(args)...) // it runs in "/"
	}
	if err := openApp(open...); err != nil {
		log.Printf("couldn't open %s (%v)", bundle, err)
		return false
	}
	return true
}

var openApp = func(args ...string) error { return exec.Command("/usr/bin/open", args...).Run() } // tests stand in for it

// macShellName is the window program's name in the Mac app, beside this one's.
const macShellName = "ChimeraApp"

// macAppOf is the .app a program belongs to, when that app opens with Chimera's window program.
func macAppOf(exe string) (string, bool) {
	dir := filepath.Dir(exe)
	bundle := filepath.Dir(filepath.Dir(dir))
	if filepath.Base(dir) != "MacOS" || filepath.Ext(bundle) != ".app" || !fileExists(filepath.Join(dir, macShellName)) {
		return "", false
	}
	return bundle, true
}

// handOverOnMac makes "open Chimera again" work on a Mac, for a program that isn't in the Mac app.
//
// Launch Services treats an app as running for as long as the process it
// launched is alive, and a second double-click only sends that process a
// "reopen" Apple event — which a windowless program with no AppKit run loop
// never sees. So before this, opening Chimera while it was running did nothing
// at all, and people took that for "it's already running" with no way back to
// the window. Now the process Launch Services started spawns a detached copy of
// itself (marked CHIMERA_DAEMON) and exits at once. macOS then sees Chimera as
// not running, so the next double-click runs main again: it finds the daemon on
// the interface port, opens its window, and exits. Returns true when this
// process should exit because the daemon is up. CHIMERA_NO_DAEMON=1 disables it.
func handOverOnMac(args []string) bool {
	mac := runtime.GOOS == "darwin" || os.Getenv("CHIMERA_HANDOVER_TEST") != "" // the override lets Linux tests exercise this path
	if !mac || os.Getenv("CHIMERA_DAEMON") != "" || os.Getenv("CHIMERA_NO_DAEMON") != "" {
		return false
	}
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	cmd := exec.Command(exe, args...)
	cmd.Env = append(os.Environ(), "CHIMERA_DAEMON=1")
	detach(cmd)
	if err := cmd.Start(); err != nil {
		log.Printf("couldn't start the background copy (%v); running in this process instead", err)
		return false
	}
	log.Printf("Handed over to the background Chimera (pid %d)", cmd.Process.Pid)
	return true
}

// versionLess reports whether dotted version a is older than b ("0.3.0" < "0.4.0").
func versionLess(a, b string) bool {
	pa, pb := strings.Split(strings.TrimSpace(a), "."), strings.Split(strings.TrimSpace(b), ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			return x < y
		}
	}
	return false
}

func runHubOnly(dir string, port int) {
	cfg := loadConfig(dir)
	if port == 0 {
		port = cfg.HostPort
	}
	if port == 0 {
		port = defaultHubPort
	}
	h := NewHub(filepath.Join(dir, "hub.json"), port)
	if cfg.Owner != "" {
		h.EnsureName(cfg.Owner + "'s network")
		h.EnsureOwner(cfg.Owner)
	}
	h.FollowName(cfg.DeviceName)
	if err := h.Start(); err != nil {
		log.Fatalf("hub: %v", err)
	}
	fmt.Printf("\nChimera hub %s is running on port %d\n", Version, port)
	fmt.Printf("Network: %s\nInvite code: %s\n\nFriends can join at:\n", h.Name(), h.Invite())
	for _, a := range localAddresses() {
		fmt.Printf("  %s:%d   (%s)\n", a.IP, port, a.Label)
	}
	fmt.Println()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
	h.Stop()
}
