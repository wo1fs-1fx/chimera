package main

// Drives for engines' models (Nov 11, the user's ask: set up the striped drives
// inside Chimera, "so other users can do an easy few clicks and go"). On a Mac
// the Models page lists the drives plugged in and the stripes made of them.
// Ticking two or more drives makes them one stripe: AppleRAID RAID 0, formatted
// APFS, the way EnvoyStripe was made by hand on Nov 6, and everything on them is
// erased. An engine's model can be copied onto a drive or a stripe, every chunk
// read back from it and compared with what was read (copyChecked), and the
// engine then loads that copy first; the copies it had stay, for when that
// drive isn't plugged in. A drive's read speed can be measured the way InferSSD
// reads (random 8 MiB reads that skip the file cache), and a stripe can be
// mounted, ejected or taken apart again. Every command is diskutil's own, and
// none of them asks for an administrator's password. Only this computer's own
// window can ask (the API's guard), never the network. macOS only for now.

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---------- what diskutil and system_profiler say ----------

type duList struct {
	AllDisksAndPartitions []duDisk `json:"AllDisksAndPartitions"`
	WholeDisks            []string `json:"WholeDisks"`
}

type duDisk struct {
	DeviceIdentifier   string    `json:"DeviceIdentifier"`
	Size               int64     `json:"Size"`
	Content            string    `json:"Content"`
	OSInternal         bool      `json:"OSInternal"`
	VolumeName         string    `json:"VolumeName"`
	MountPoint         string    `json:"MountPoint"`
	Partitions         []duPart  `json:"Partitions"`
	APFSVolumes        []duVol   `json:"APFSVolumes"`
	APFSPhysicalStores []duStore `json:"APFSPhysicalStores"`
}

type duPart struct {
	DeviceIdentifier string `json:"DeviceIdentifier"`
	Content          string `json:"Content"`
	DiskUUID         string `json:"DiskUUID"`
	VolumeName       string `json:"VolumeName"`
	MountPoint       string `json:"MountPoint"`
	Size             int64  `json:"Size"`
}

type duVol struct {
	DeviceIdentifier string `json:"DeviceIdentifier"`
	VolumeName       string `json:"VolumeName"`
	MountPoint       string `json:"MountPoint"`
	Size             int64  `json:"Size"`
	CapacityInUse    int64  `json:"CapacityInUse"`
	OSInternal       bool   `json:"OSInternal"`
}

type duStore struct {
	DeviceIdentifier string `json:"DeviceIdentifier"`
	Store            string `json:"APFSPhysicalStore"` // diskutil info's name for it
}

type duInfo struct {
	DeviceIdentifier   string    `json:"DeviceIdentifier"`
	MediaName          string    `json:"MediaName"`
	BusProtocol        string    `json:"BusProtocol"`
	VirtualOrPhysical  string    `json:"VirtualOrPhysical"`
	Internal           bool      `json:"Internal"`
	SolidState         bool      `json:"SolidState"`
	DeviceTreePath     string    `json:"DeviceTreePath"`
	Size               int64     `json:"Size"`
	VolumeName         string    `json:"VolumeName"`
	APFSPhysicalStores []duStore `json:"APFSPhysicalStores"`
}

type duRAIDList struct {
	Sets []duRAID `json:"AppleRAIDSets"`
}

type duRAID struct {
	Name    string `json:"Name"`
	UUID    string `json:"AppleRAIDSetUUID"`
	BSD     string `json:"BSD Name"`
	Status  string `json:"Status"`
	Level   string `json:"Level"`
	Size    int64  `json:"Size"`
	Members []struct {
		UUID   string `json:"AppleRAIDMemberUUID"`
		BSD    string `json:"BSD Name"`
		Status string `json:"MemberStatus"`
	} `json:"Members"`
}

// driveJSON runs a command that lists disks and gives back JSON: diskutil's and
// hdiutil's -plist goes through plutil. Tests replace it, so they never ask a
// real disk anything.
var driveJSON = func(ctx context.Context, name string, args ...string) ([]byte, error) {
	out, err := exec.CommandContext(ctx, name, args...).Output()
	if err != nil {
		return nil, fmt.Errorf("%s %s: %v", name, strings.Join(args, " "), err)
	}
	if name == "system_profiler" {
		return out, nil
	}
	cmd := exec.CommandContext(ctx, "plutil", "-convert", "json", "-o", "-", "-")
	cmd.Stdin = strings.NewReader(string(out))
	return cmd.Output()
}

// driveDo runs a diskutil command that changes disks (makes, erases, mounts or
// ejects), telling line each line it prints. Tests replace it.
var driveDo = func(ctx context.Context, line func(string), args ...string) error {
	cmd := exec.CommandContext(ctx, "diskutil", args...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return err
	}
	var last []string
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if l == "" {
			continue
		}
		line(l)
		if last = append(last, l); len(last) > 8 {
			last = last[1:]
		}
	}
	if err := cmd.Wait(); err != nil {
		for i := len(last) - 1; i >= 0; i-- {
			if l := strings.ToLower(last[i]); strings.Contains(l, "error") || strings.Contains(l, "fail") || strings.Contains(l, "couldn't") || strings.Contains(l, "could not") || strings.Contains(l, "unable") {
				return errors.New(last[i])
			}
		}
		if len(last) > 0 {
			return errors.New(last[len(last)-1])
		}
		return err
	}
	return nil
}

func driveList(ctx context.Context, v any, args ...string) error {
	b, err := driveJSON(ctx, "diskutil", args...)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

var (
	wholeDiskRe = regexp.MustCompile(`^(disk\d+)`)
	snapshotRe  = regexp.MustCompile(`^disk\d+s\d+s\d+$`) // disk3s1s1: a sealed system snapshot
)

// wholeOf is the whole disk a partition or volume is on ("disk4s2" is on "disk4").
func wholeOf(id string) string {
	if m := wholeDiskRe.FindStringSubmatch(id); m != nil {
		return m[1]
	}
	return id
}

// A drive's Thunderbolt bus: its controller in the device tree is apciec<N>,
// the bus system_profiler calls thunderboltusb4_bus_<N> (checked on the
// Studio: the two Envoys on buses 4 and 5 are under apciec4 and apciec5).
var tbBusRe = regexp.MustCompile(`/apciec(\d+)@`)

// tbBus is one Thunderbolt bus: what's plugged into it and how fast it talks.
type tbBus struct {
	Bus     int
	Devices []tbDevice
}

type tbDevice struct {
	Name, Vendor, Speed string
}

var tbNameRe = regexp.MustCompile(`bus_(\d+)$`)

func parseThunderbolt(b []byte) map[int]tbBus {
	var top struct {
		Items []map[string]any `json:"SPThunderboltDataType"`
	}
	if json.Unmarshal(b, &top) != nil {
		return nil
	}
	str := func(v any) string { s, _ := v.(string); return s }
	out := map[int]tbBus{}
	for _, bus := range top.Items {
		m := tbNameRe.FindStringSubmatch(str(bus["_name"]))
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		tb := tbBus{Bus: n}
		var walk func(items []any)
		walk = func(items []any) {
			for _, it := range items {
				dev, ok := it.(map[string]any)
				if !ok {
					continue
				}
				d := tbDevice{Name: str(dev["device_name_key"]), Vendor: str(dev["vendor_name_key"])}
				if up, ok := dev["receptacle_upstream_ambiguous_tag"].(map[string]any); ok {
					d.Speed = str(up["current_speed_key"])
				}
				tb.Devices = append(tb.Devices, d)
				if sub, ok := dev["_items"].([]any); ok {
					walk(sub)
				}
			}
		}
		items, _ := bus["_items"].([]any)
		walk(items)
		out[n] = tb
	}
	return out
}

var gbpsRe = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*Gb/s`)

func gbps(s string) float64 {
	if strings.HasPrefix(strings.ToLower(s), "up to") {
		return 0 // a port's best, with nothing plugged in
	}
	if m := gbpsRe.FindStringSubmatch(s); m != nil {
		v, _ := strconv.ParseFloat(m[1], 64)
		return v
	}
	return 0
}

// ---------- what the Models page shows ----------

type DrivesView struct {
	Supported bool         `json:"supported"`
	Why       string       `json:"why,omitempty"`
	Error     string       `json:"error,omitempty"`
	Stripes   []StripeView `json:"stripes"`
	Drives    []DriveView  `json:"drives"` // drives that aren't in a stripe
	Internal  *DriveView   `json:"internal,omitempty"`
	// Away: drives an engine has a copy of its model on that aren't plugged in.
	Away    []AwayView    `json:"away,omitempty"`
	Engines []DriveEngine `json:"engines"`
	Job     *DriveJob     `json:"job,omitempty"`
	// Waiting: this listing is the last one, as the one under way takes long.
	Waiting string `json:"waiting,omitempty"`
}

type DriveView struct {
	ID        string       `json:"id"`  // disk4: it changes when the drive is plugged in again
	Key       string       `json:"key"` // which drive it is, so a click can't erase another one
	Name      string       `json:"name"`
	Size      int64        `json:"size"`
	SSD       bool         `json:"ssd"`
	Link      LinkView     `json:"link"`
	Volumes   []VolumeView `json:"volumes"`
	Note      string       `json:"note,omitempty"`
	CanStripe bool         `json:"can_stripe"`
	Why       string       `json:"why,omitempty"` // why it can't go into a stripe
}

type LinkView struct {
	Kind   string  `json:"kind"`   // Thunderbolt, USB, PCI-Express, SATA, Disk Image
	Bus    int     `json:"bus"`    // its Thunderbolt bus; -1 when unknown
	Speed  string  `json:"speed"`  // "80 Gb/s"
	Gbps   float64 `json:"gbps"`   // 80
	Device string  `json:"device"` // the enclosure: "Envoy Ultra"
	Shared int     `json:"shared"` // other devices on its bus
	Lanes  string  `json:"lanes,omitempty"`
}

type StripeView struct {
	UUID    string       `json:"uuid"`
	Key     string       `json:"key"`
	Name    string       `json:"name"`
	Level   string       `json:"level"`  // Stripe (or Mirror, Concat: listed, not made here)
	Status  string       `json:"status"` // Online, Degraded, Offline, Failed
	Device  string       `json:"device,omitempty"`
	Size    int64        `json:"size"`
	Members []DriveView  `json:"members"` // the ones plugged in
	Missing int          `json:"missing"`
	Volumes []VolumeView `json:"volumes"`
}

type VolumeView struct {
	Name   string       `json:"name"`
	Device string       `json:"device"`
	Mount  string       `json:"mount,omitempty"`
	Size   int64        `json:"size"`
	Used   int64        `json:"used"`
	Free   int64        `json:"free"`
	Models []ModelHere  `json:"models,omitempty"`
	Speed  *SpeedResult `json:"speed,omitempty"`
}

// ModelHere is an engine's model found on a volume.
type ModelHere struct {
	Engine string `json:"engine"`
	Name   string `json:"name"`
	Path   string `json:"path"`
	Bytes  int64  `json:"bytes"`
	Loads  bool   `json:"loads"`  // the engine loads it from here now
	Copied bool   `json:"copied"` // Chimera made this copy
}

type AwayView struct {
	Name    string   `json:"name"`
	Engines []string `json:"engines"`
}

// DriveEngine is an engine's model as the drives see it.
type DriveEngine struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Path    string `json:"path,omitempty"` // the copy it loads now
	Where   string `json:"where,omitempty"`
	Bytes   int64  `json:"bytes"`
	Files   int    `json:"files"`
	Running bool   `json:"running"`
	From    string `json:"from,omitempty"` // the copy its running server reads
}

// SpeedResult is a volume's last speed test.
type SpeedResult struct {
	Read  float64 `json:"read"`            // bytes a second
	Write float64 `json:"write,omitempty"` // when a test file was written
	How   string  `json:"how"`
	At    string  `json:"at"`
	Busy  string  `json:"busy,omitempty"` // an engine was reading from it meanwhile
}

// DriveJob is the one thing the drives are doing (making a stripe, copying a
// model, testing...), shown on the Models page as it goes; it stays until the
// next one starts or it's put away.
type DriveJob struct {
	ID      int     `json:"id"`
	Kind    string  `json:"kind"` // stripe, copy, test, eject, mount, split
	Title   string  `json:"title"`
	Line    string  `json:"line,omitempty"`
	Phase   string  `json:"phase,omitempty"` // a copy's: copy, check
	Done    int64   `json:"done,omitempty"`
	Total   int64   `json:"total,omitempty"`
	Rate    float64 `json:"rate,omitempty"` // bytes a second, lately
	State   string  `json:"state"`          // running, done, failed, stopped
	Result  string  `json:"result,omitempty"`
	Error   string  `json:"error,omitempty"`
	CanStop bool    `json:"can_stop,omitempty"`
	Volume  string  `json:"volume,omitempty"` // what it made or worked on (a mount point)
	Secs    float64 `json:"secs"`

	started  time.Time
	rateAt   time.Time
	rateDone int64
}

// ---------- the manager ----------

type DriveManager struct {
	app   *App
	tests string // drive-tests.json: the last speed test of each volume

	mu        sync.Mutex
	job       *DriveJob
	cancel    context.CancelFunc
	nextJob   int
	notedAt   time.Time
	infos     map[string]duInfo
	tb        map[int]tbBus
	tbFor     string
	tbAt      time.Time
	tbBusy    bool
	view      *DrivesView
	viewStart time.Time     // when the listing in view began
	viewAt    time.Time     // and when it was done (zero: stale, list again)
	building  chan struct{} // the listing under way, closed when it's done
	buildAt   time.Time     // when it began
	speeds    map[string]SpeedResult
	start     string // the whole disk this Mac starts up from
}

func NewDriveManager(app *App, dataDir string) *DriveManager {
	d := &DriveManager{app: app, tests: filepath.Join(dataDir, "drive-tests.json"), infos: map[string]duInfo{}, speeds: map[string]SpeedResult{}}
	if b, err := os.ReadFile(d.tests); err == nil {
		_ = json.Unmarshal(b, &d.speeds)
	}
	return d
}

// drivesSupported: diskutil's AppleRAID is the Mac's own.
func drivesSupported() bool { return runtime.GOOS == "darwin" }

// Job is the drives' job for the state stream (a copy), or nil.
func (d *DriveManager) Job() *DriveJob {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.job == nil {
		return nil
	}
	j := *d.job
	if j.State == "running" {
		j.Secs = round1(time.Since(j.started).Seconds())
	}
	return &j
}

// A listing that takes longer than listWait (macOS waiting for the person to
// let Chimera read a drive, say) gives the panel the last one, with a note.
var listWait = 5 * time.Second

var errListSlow = errors.New("listing the drives is taking too long: macOS may be asking whether Chimera can read one of them (if so, click Allow), then try again")

// List says what's plugged in, for the panel: a listing at most 1.5 s old, or
// with fresh one begun after it was asked. It's asked every few seconds while
// the Models page is open.
func (d *DriveManager) List(ctx context.Context, fresh bool) DrivesView {
	if !drivesSupported() {
		return DrivesView{Why: "Setting up drives works on macOS for now.", Stripes: []StripeView{}, Drives: []DriveView{}, Engines: []DriveEngine{}}
	}
	v, err := d.list(fresh, listWait)
	if err != nil {
		v.Waiting = "Listing the drives is taking a while: macOS may be asking whether Chimera can read one of them. If it asks, click Allow."
	}
	v.Job = d.Job()
	return v
}

// listNow is a listing begun after it was asked, for what changes drives: it
// waits as long as a listing takes, two minutes at most, and never hands back
// an older one.
func (d *DriveManager) listNow() (DrivesView, error) {
	if !drivesSupported() {
		return DrivesView{}, errors.New("setting up drives works on macOS for now")
	}
	v, err := d.list(true, 2*time.Minute)
	if err != nil {
		return v, err
	}
	if v.Error != "" {
		return v, errors.New(v.Error)
	}
	v.Job = d.Job()
	return v, nil
}

// list waits for a listing (see List) up to wait, then gives the last one
// and errListSlow. Listings run one at a time on a goroutine of their own,
// on their own clock: one that macOS holds up holds up nobody for longer than
// wait (on Nov 11 a file on EnvoyStripe that macOS wouldn't let Chimera open
// until the person answered its prompt froze the whole window), and a window
// that reloads mid-listing can't kill diskutil for the others waiting on it.
func (d *DriveManager) list(fresh bool, wait time.Duration) (DrivesView, error) {
	asked := time.Now()
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	for {
		d.mu.Lock()
		if v := d.view; v != nil && (fresh && !d.viewStart.Before(asked) || !fresh && time.Since(d.viewAt) < 1500*time.Millisecond) {
			out := *v
			d.mu.Unlock()
			return out, nil
		}
		if d.building == nil {
			d.building, d.buildAt = make(chan struct{}), time.Now()
			go d.runBuild(d.building, d.buildAt)
		}
		ch := d.building
		last := DrivesView{Supported: true, Stripes: []StripeView{}, Drives: []DriveView{}, Engines: []DriveEngine{}}
		if d.view != nil {
			last = *d.view
		}
		d.mu.Unlock()
		select {
		case <-ch: // and look again: begun before this was asked, a fresh one waits for the next
		case <-deadline.C:
			return last, errListSlow
		}
	}
}

func (d *DriveManager) runBuild(done chan struct{}, began time.Time) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	v, err := d.build(ctx)
	if err != nil {
		log.Printf("drives: %v", err)
		v.Error = "Couldn't list the drives: " + err.Error()
	}
	d.mu.Lock()
	d.view, d.viewStart, d.viewAt, d.building = &v, began, time.Now(), nil
	d.mu.Unlock()
	close(done)
}

// forget has the next listing look again (the last one stays, to show meanwhile).
func (d *DriveManager) forget() {
	d.mu.Lock()
	d.viewStart, d.viewAt = time.Time{}, time.Time{}
	d.mu.Unlock()
}

// info is diskutil's info on a disk, kept while what's on it stays the same.
func (d *DriveManager) info(ctx context.Context, id, key string) duInfo {
	d.mu.Lock()
	if in, ok := d.infos[key]; ok {
		d.mu.Unlock()
		return in
	}
	d.mu.Unlock()
	var in duInfo
	if err := driveList(ctx, &in, "info", "-plist", id); err != nil {
		return duInfo{DeviceIdentifier: id}
	}
	d.mu.Lock()
	if len(d.infos) > 200 {
		d.infos = map[string]duInfo{}
	}
	d.infos[key] = in
	d.mu.Unlock()
	return in
}

// startDisk is the whole disk the Mac starts up from (the physical store of /).
func (d *DriveManager) startDisk(ctx context.Context) string {
	d.mu.Lock()
	s := d.start
	d.mu.Unlock()
	if s != "" {
		return s
	}
	var in duInfo
	if driveList(ctx, &in, "info", "-plist", "/") != nil || len(in.APFSPhysicalStores) == 0 {
		return ""
	}
	st := in.APFSPhysicalStores[0].Store
	if st == "" {
		st = in.APFSPhysicalStores[0].DeviceIdentifier
	}
	s = wholeOf(st)
	d.mu.Lock()
	d.start = s
	d.mu.Unlock()
	return s
}

// thunderbolt is what's on each Thunderbolt bus. system_profiler takes about 2 s,
// so it's read in the background when the drives change, and once a minute.
func (d *DriveManager) thunderbolt(disks string) map[int]tbBus {
	d.mu.Lock()
	defer d.mu.Unlock()
	if (d.tbFor != disks || time.Since(d.tbAt) > time.Minute) && !d.tbBusy {
		d.tbBusy = true
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			b, err := driveJSON(ctx, "system_profiler", "SPThunderboltDataType", "-json")
			var m map[int]tbBus
			if err == nil {
				m = parseThunderbolt(b)
			}
			d.mu.Lock()
			d.tb, d.tbFor, d.tbAt, d.tbBusy = m, disks, time.Now(), false
			d.viewStart, d.viewAt = time.Time{}, time.Time{} // list again, with the buses
			d.mu.Unlock()
		}()
	}
	return d.tb
}

// testImages are disk images that count as drives, for trying this out without
// a real drive: only with CHIMERA_TEST_DRIVE_IMAGES set to the folder the images
// are in (drives_test.go and the checks by hand use it; nothing else does).
// Then only they are listed, so a test copy of Chimera can't touch a real drive.
func testImages(ctx context.Context) map[string]bool {
	dir := os.Getenv("CHIMERA_TEST_DRIVE_IMAGES")
	if dir == "" {
		return nil
	}
	out := map[string]bool{}
	dir = filepath.Clean(dir) + string(filepath.Separator)
	b, err := driveJSON(ctx, "hdiutil", "info", "-plist")
	if err != nil {
		return out
	}
	var info struct {
		Images []struct {
			Path     string `json:"image-path"`
			Entities []struct {
				Dev string `json:"dev-entry"`
			} `json:"system-entities"`
		} `json:"images"`
	}
	if json.Unmarshal(b, &info) != nil {
		return out
	}
	for _, im := range info.Images {
		if !strings.HasPrefix(im.Path, dir) {
			continue
		}
		for _, e := range im.Entities { // the image's own disk comes first; a stripe made of it is listed after
			if id := strings.TrimPrefix(e.Dev, "/dev/"); wholeOf(id) == id {
				out[id] = true
				break
			}
		}
	}
	return out
}

func shortKey(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(h[:8])
}

// space is a mounted volume's size and free space (statfs; 0s when it can't).
func space(mount string) (size, free int64) {
	return volumeSpace(mount)
}

func (d *DriveManager) build(ctx context.Context) (DrivesView, error) {
	v := DrivesView{Supported: true, Stripes: []StripeView{}, Drives: []DriveView{}, Engines: []DriveEngine{}}
	var all, ext duList
	if err := driveList(ctx, &all, "list", "-plist"); err != nil {
		return v, err
	}
	if err := driveList(ctx, &ext, "list", "-plist", "external", "physical"); err != nil {
		return v, err
	}
	var raid duRAIDList
	_ = driveList(ctx, &raid, "appleRAID", "list", "-plist") // none: nothing to say
	images := testImages(ctx)

	byID := map[string]*duDisk{}
	containers := map[string]*duDisk{} // an APFS container by the store it's on
	for i := range all.AllDisksAndPartitions {
		c := &all.AllDisksAndPartitions[i]
		byID[c.DeviceIdentifier] = c
		for _, s := range c.APFSPhysicalStores {
			containers[s.DeviceIdentifier] = c
		}
	}
	setOf := map[string]*duRAID{} // a member's whole disk -> its set
	virtual := map[string]bool{}  // a stripe's own disk: never a drive
	for i := range raid.Sets {
		virtual[raid.Sets[i].BSD] = true
		for _, m := range raid.Sets[i].Members {
			if m.BSD != "" {
				setOf[wholeOf(m.BSD)] = &raid.Sets[i]
			}
		}
	}

	// volumesOn: the volumes on a partition or a whole disk (an APFS container's,
	// or one of its own: HFS+, ExFAT, FAT).
	volumesOn := func(id, name, mount string, size int64) []VolumeView {
		if c := containers[id]; c != nil {
			var used int64
			for _, av := range c.APFSVolumes {
				used += av.CapacityInUse
			}
			var out []VolumeView
			for _, av := range c.APFSVolumes {
				if av.OSInternal || snapshotRe.MatchString(av.DeviceIdentifier) { // system parts, sealed snapshots
					continue
				}
				vv := VolumeView{Name: av.VolumeName, Device: av.DeviceIdentifier, Mount: av.MountPoint, Size: c.Size, Used: av.CapacityInUse, Free: c.Size - used}
				if vv.Mount != "" {
					if _, free := space(vv.Mount); free > 0 {
						vv.Free = free
					}
				}
				out = append(out, vv)
			}
			return out
		}
		if name == "" && mount == "" {
			return nil
		}
		vv := VolumeView{Name: name, Device: id, Mount: mount, Size: size}
		if mount != "" {
			if total, free := space(mount); total > 0 {
				vv.Size, vv.Free, vv.Used = total, free, total-free
			}
		}
		return []VolumeView{vv}
	}

	physical := append([]string(nil), ext.WholeDisks...)
	if images != nil {
		physical = nil // trying it out on disk images: only they
	}
	for id := range images {
		physical = append(physical, id)
	}
	sort.Slice(physical, func(i, j int) bool { return diskNum(physical[i]) < diskNum(physical[j]) })
	tb := d.thunderbolt(strings.Join(physical, ","))
	start := d.startDisk(ctx)
	running := d.app.engines.RunningFrom()
	dataDir := d.app.dataDir

	drives := map[string]DriveView{}
	for _, id := range physical {
		disk := byID[id]
		if disk == nil || virtual[id] || len(disk.APFSPhysicalStores) > 0 {
			continue
		}
		keyParts := []string{id, strconv.FormatInt(disk.Size, 10), disk.Content}
		for _, p := range disk.Partitions {
			keyParts = append(keyParts, p.DiskUUID, p.Content)
		}
		in := d.info(ctx, id, strings.Join(keyParts, "|"))
		if !images[id] && (in.Internal || in.VirtualOrPhysical == "Virtual" || in.BusProtocol == "Disk Image") {
			continue
		}
		dv := DriveView{ID: id, Name: in.MediaName, Size: disk.Size, SSD: in.SolidState, Link: LinkView{Kind: in.BusProtocol, Bus: -1}}
		if dv.Name == "" {
			dv.Name = "Drive " + id
		}
		dv.Key = shortKey(append(keyParts, in.MediaName, in.DeviceTreePath)...)
		if m := tbBusRe.FindStringSubmatch(in.DeviceTreePath); m != nil && in.BusProtocol == "PCI-Express" {
			dv.Link.Kind = "Thunderbolt"
			dv.Link.Bus, _ = strconv.Atoi(m[1])
			if b, ok := tb[dv.Link.Bus]; ok && len(b.Devices) > 0 {
				dv.Link.Speed, dv.Link.Gbps = b.Devices[0].Speed, gbps(b.Devices[0].Speed)
				dv.Link.Device = strings.TrimSpace(b.Devices[len(b.Devices)-1].Name)
				dv.Link.Shared = len(b.Devices) - 1
			}
		}
		oldStripe := false
		if len(disk.Partitions) == 0 {
			dv.Volumes = append(dv.Volumes, volumesOn(id, disk.VolumeName, disk.MountPoint, disk.Size)...)
		}
		for _, p := range disk.Partitions {
			switch {
			case p.Content == "EFI" || p.Content == "Apple_Boot" || p.Content == "Apple_APFS_ISC" || p.Content == "Apple_APFS_Recovery":
			case p.Content == "Apple_RAID_Offline":
				oldStripe = true
			case p.Content == "Apple_RAID":
			default:
				dv.Volumes = append(dv.Volumes, volumesOn(p.DeviceIdentifier, p.VolumeName, p.MountPoint, p.Size)...)
			}
		}
		if dv.Volumes == nil {
			dv.Volumes = []VolumeView{}
		}
		switch {
		case setOf[id] != nil:
			dv.Why = "it's in the stripe " + setOf[id].Name
		case id == start:
			dv.Why = "this Mac starts up from it"
		case oldStripe && len(dv.Volumes) == 0:
			dv.Note = "Left from a stripe that was taken apart: nothing on it."
		}
		for _, vv := range dv.Volumes {
			if vv.Mount == "" {
				continue
			}
			if inside(dataDir, vv.Mount) {
				dv.Why = "Chimera's own files are on it"
			}
			for eid, from := range running {
				if inside(from, vv.Mount) {
					dv.Why = d.app.engines.Name(eid) + " is reading its model from it: stop it first"
				}
			}
		}
		dv.CanStripe = dv.Why == ""
		drives[id] = dv
	}

	for _, set := range raid.Sets {
		if images != nil && !imagesOnly(set, images) {
			continue
		}
		sv := StripeView{UUID: set.UUID, Name: set.Name, Level: set.Level, Status: set.Status, Device: set.BSD, Size: set.Size, Members: []DriveView{}, Volumes: []VolumeView{}}
		keys := []string{set.UUID, set.BSD}
		for _, m := range set.Members {
			if m.BSD == "" {
				sv.Missing++
				continue
			}
			if dv, ok := drives[wholeOf(m.BSD)]; ok {
				sv.Members = append(sv.Members, dv)
				keys = append(keys, dv.Key)
			} else {
				keys = append(keys, m.BSD)
			}
		}
		sv.Key = shortKey(keys...)
		if c := byID[set.BSD]; c != nil && set.BSD != "" {
			if len(c.Partitions) == 0 {
				sv.Volumes = append(sv.Volumes, volumesOn(set.BSD, c.VolumeName, c.MountPoint, c.Size)...)
			}
			for _, p := range c.Partitions {
				if p.Content != "EFI" {
					sv.Volumes = append(sv.Volumes, volumesOn(p.DeviceIdentifier, p.VolumeName, p.MountPoint, p.Size)...)
				}
			}
		}
		v.Stripes = append(v.Stripes, sv)
	}
	for _, id := range physical {
		if dv, ok := drives[id]; ok && setOf[id] == nil {
			v.Drives = append(v.Drives, dv)
		}
	}

	// The internal drive, to compare with.
	if start != "" {
		in := d.info(ctx, start, "start|"+start)
		size, free := space("/System/Volumes/Data")
		if size == 0 {
			size, free = space("/")
		}
		v.Internal = &DriveView{ID: start, Name: in.MediaName, Size: size, SSD: in.SolidState, Link: LinkView{Kind: "Internal", Bus: -1},
			Volumes: []VolumeView{{Name: "Macintosh HD", Device: start, Mount: "/", Size: size, Free: free, Used: size - free}}}
	}

	d.addModels(&v)
	d.mu.Lock()
	speeds := d.speeds
	d.mu.Unlock()
	eachVolume(&v, func(vv *VolumeView) {
		if r, ok := speeds[speedKey(*vv)]; ok {
			r := r
			vv.Speed = &r
		}
	})
	return v, nil
}

// imagesOnly: every drive of the set that's plugged in is a test image.
func imagesOnly(set duRAID, images map[string]bool) bool {
	for _, m := range set.Members {
		if m.BSD != "" && !images[wholeOf(m.BSD)] {
			return false
		}
	}
	return true
}

// eachVolume calls fn on every volume of the view.
func eachVolume(v *DrivesView, fn func(*VolumeView)) {
	for i := range v.Stripes {
		for j := range v.Stripes[i].Volumes {
			fn(&v.Stripes[i].Volumes[j])
		}
	}
	for i := range v.Drives {
		for j := range v.Drives[i].Volumes {
			fn(&v.Drives[i].Volumes[j])
		}
	}
	if v.Internal != nil {
		for j := range v.Internal.Volumes {
			fn(&v.Internal.Volumes[j])
		}
	}
}

func speedKey(vv VolumeView) string {
	if vv.Mount == "/" {
		return "internal"
	}
	return vv.Name + "|" + strconv.FormatInt(vv.Size, 10)
}

func diskNum(id string) int {
	n, _ := strconv.Atoi(strings.TrimPrefix(wholeOf(id), "disk"))
	return n
}

// inside says whether path is mount or under it.
func inside(path, mount string) bool {
	if path == "" || mount == "" {
		return false
	}
	if mount == "/" {
		return !strings.HasPrefix(path, "/Volumes/")
	}
	return path == mount || strings.HasPrefix(path, strings.TrimRight(mount, "/")+"/")
}

// addModels says where each engine's model is: on which volumes, which copy
// it loads now, and the drives its copies are on that aren't plugged in.
func (d *DriveManager) addModels(v *DrivesView) {
	away := map[string][]string{}
	for _, em := range d.app.engines.Models() {
		de := DriveEngine{ID: em.ID, Name: em.Name, Path: em.Loads, Running: em.Running, From: em.RunningFrom}
		if em.Loads != "" {
			if files, total, err := modelFiles(em.Loads); err == nil {
				de.Bytes, de.Files = total, len(files)
			}
			de.Where = volumeLabel(em.Loads)
		}
		v.Engines = append(v.Engines, de)
		for _, p := range em.Paths {
			placed := false
			if fileExists(p) {
				eachVolume(v, func(vv *VolumeView) {
					if placed || vv.Mount == "" || !inside(p, vv.Mount) {
						return
					}
					placed = true
					mh := ModelHere{Engine: em.ID, Name: em.Name, Path: p, Loads: p == em.Loads, Copied: em.Copies[p]}
					if p == em.Loads {
						mh.Bytes = de.Bytes
					} else if _, total, err := modelFiles(p); err == nil {
						mh.Bytes = total
					}
					vv.Models = append(vv.Models, mh)
				})
			}
			if !placed && strings.HasPrefix(p, "/Volumes/") {
				name := strings.SplitN(strings.TrimPrefix(p, "/Volumes/"), "/", 2)[0]
				if !fileExists("/Volumes/" + name) {
					away[name] = appendNew(away[name], em.Name)
				}
			}
		}
	}
	listed := map[string]bool{} // plugged in, if maybe not mounted: not away
	eachVolume(v, func(vv *VolumeView) { listed[vv.Name] = true })
	for _, s := range v.Stripes {
		listed[s.Name] = true
	}
	for name, engines := range away {
		if !listed[name] {
			v.Away = append(v.Away, AwayView{Name: name, Engines: engines})
		}
	}
	sort.Slice(v.Away, func(i, j int) bool { return v.Away[i].Name < v.Away[j].Name })
}

func appendNew(list []string, s string) []string {
	for _, x := range list {
		if x == s {
			return list
		}
	}
	return append(list, s)
}

// volumeLabel names the drive a path is on: the volume's name, or "the internal drive".
func volumeLabel(p string) string {
	if strings.HasPrefix(p, "/Volumes/") {
		return strings.SplitN(strings.TrimPrefix(p, "/Volumes/"), "/", 2)[0]
	}
	return "the internal drive"
}

// ---------- jobs ----------

// errDriveBusy: the drives do one thing at a time.
type errDriveBusy struct{ title string }

func (e errDriveBusy) Error() string { return "the drives are busy: " + e.title }

// begin starts the drives' one job, or says what's already running.
func (d *DriveManager) begin(kind, title string, canStop bool, run func(ctx context.Context, j *jobCtl) (string, error)) (*DriveJob, error) {
	d.mu.Lock()
	if d.job != nil && d.job.State == "running" {
		t := d.job.Title
		d.mu.Unlock()
		return nil, errDriveBusy{t}
	}
	d.nextJob++
	ctx, cancel := context.WithCancel(context.Background())
	j := &DriveJob{ID: d.nextJob, Kind: kind, Title: title, State: "running", CanStop: canStop, started: time.Now()}
	d.job, d.cancel = j, cancel
	d.mu.Unlock()
	log.Printf("drives: %s", title)
	d.app.notify()
	go func() {
		defer cancel()
		ctl := &jobCtl{d: d, j: j}
		result, err := run(ctx, ctl)
		d.mu.Lock()
		j.Secs = round1(time.Since(j.started).Seconds())
		j.CanStop, j.Rate = false, 0
		switch {
		case err != nil && ctx.Err() != nil:
			j.State, j.Error = "stopped", "Stopped."
			if result != "" {
				j.Error = result
			}
		case err != nil:
			j.State, j.Error = "failed", err.Error()
		default:
			j.State, j.Result = "done", result
		}
		d.viewStart, d.viewAt = time.Time{}, time.Time{} // the drives changed: list again
		d.mu.Unlock()
		if err != nil {
			log.Printf("drives: %s: %s (%v)", title, j.State, err)
		} else {
			log.Printf("drives: %s: %s", title, result)
		}
		d.app.notify()
	}()
	return d.Job(), nil
}

type jobCtl struct {
	d *DriveManager
	j *DriveJob
}

// say sets the job's line (what it's doing now).
func (c *jobCtl) say(line string) {
	c.d.mu.Lock()
	c.j.Line = line
	c.d.mu.Unlock()
	c.d.noteSoon()
}

// progress sets a copy's or a check's progress, and how fast it's going.
func (c *jobCtl) progress(phase string, done, total int64) {
	c.d.mu.Lock()
	j := c.j
	now := time.Now()
	if j.Phase != phase {
		j.Phase, j.rateAt, j.rateDone, j.Rate = phase, now, done, 0
	} else if dt := now.Sub(j.rateAt).Seconds(); dt >= 1 {
		r := float64(done-j.rateDone) / dt
		if j.Rate == 0 {
			j.Rate = r
		} else {
			j.Rate = 0.6*j.Rate + 0.4*r
		}
		j.rateAt, j.rateDone = now, done
	}
	j.Done, j.Total = done, total
	c.d.mu.Unlock()
	c.d.noteSoon()
}

func (c *jobCtl) volume(mount string) {
	c.d.mu.Lock()
	c.j.Volume = mount
	c.d.mu.Unlock()
}

// noteSoon tells the window, at most four times a second.
func (d *DriveManager) noteSoon() {
	d.mu.Lock()
	ok := time.Since(d.notedAt) > 250*time.Millisecond
	if ok {
		d.notedAt = time.Now()
	}
	d.mu.Unlock()
	if ok {
		d.app.notify()
	}
}

// Stop stops the running job if it can be stopped (a copy, a check, a test).
func (d *DriveManager) Stop() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.job == nil || d.job.State != "running" || !d.job.CanStop || d.cancel == nil {
		return false
	}
	d.cancel()
	return true
}

// Dismiss puts a finished job away.
func (d *DriveManager) Dismiss(id int) {
	d.mu.Lock()
	if d.job != nil && d.job.State != "running" && (id == 0 || d.job.ID == id) {
		d.job = nil
	}
	d.mu.Unlock()
	d.app.notify()
}

// StopAll stops a copy or a test when Chimera quits (a part file is removed;
// diskutil's own work can't be stopped halfway and isn't).
func (d *DriveManager) StopAll() {
	d.Stop()
}

// ---------- making a stripe ----------

type drivePick struct {
	ID  string `json:"id"`
	Key string `json:"key"`
}

var stripeNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _-]{0,29}$`)

// MakeStripe erases the drives picked and makes them one stripe called name,
// formatted APFS. Each drive must still be the one the window showed (its key).
func (d *DriveManager) MakeStripe(ctx context.Context, name string, picks []drivePick) (*DriveJob, error) {
	name = strings.TrimSpace(name)
	if !stripeNameRe.MatchString(name) || strings.HasSuffix(name, " ") {
		return nil, errors.New("give the stripe a name of letters and numbers (spaces, - and _ too), up to 30 of them")
	}
	if len(picks) < 2 {
		return nil, errors.New("a stripe needs two drives or more")
	}
	v, err := d.listNow()
	if err != nil {
		return nil, err
	}
	for _, s := range v.Stripes {
		if strings.EqualFold(s.Name, name) {
			return nil, fmt.Errorf("there's already a stripe called %s: pick another name", name)
		}
	}
	if fileExists("/Volumes/" + name) { // macOS would mount the new one as "<name> 1"
		return nil, fmt.Errorf("there's already a drive called %s: pick another name", name)
	}
	var ids []string
	var picked []DriveView
	seen := map[string]bool{}
	for _, p := range picks {
		dv, ok := findAnyDrive(v, p.ID)
		switch {
		case !ok:
			return nil, fmt.Errorf("%s isn't plugged in any more: look again", p.ID)
		case dv.Key != p.Key:
			return nil, fmt.Errorf("the drive at %s isn't the one you picked (it was unplugged or swapped): look again", p.ID)
		case !dv.CanStripe:
			return nil, fmt.Errorf("%s can't go into a stripe: %s", dv.Name, dv.Why)
		case seen[p.ID]:
			return nil, fmt.Errorf("%s is picked twice", dv.Name)
		}
		seen[p.ID] = true
		ids = append(ids, dv.ID)
		picked = append(picked, dv)
	}
	mounts := volumeMounts(picked)
	title := fmt.Sprintf("Making the stripe %s from %d drives", name, len(ids))
	return d.begin("stripe", title, false, func(_ context.Context, c *jobCtl) (string, error) {
		c.say("Erasing the drives and making the stripe…")
		dctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute) // not stopped halfway
		defer cancel()
		args := append([]string{"appleRAID", "create", "stripe", name, "APFS"}, ids...)
		log.Printf("drives: diskutil %s", strings.Join(args, " "))
		defer d.app.bigsOf().hold(mounts)() // a big model on its way there has a file open, and macOS won't unmount it then
		err := driveDo(dctx, func(l string) { c.say(l) }, args...)
		if err != nil { // it may have erased some of them, or none
			mounts = volumeMounts(d.changed(picked))
		}
		d.app.engines.DropCopiesUnder(mounts) // whatever was on those drives is gone
		d.app.bigsOf().erased(mounts)
		if err != nil {
			return "", fmt.Errorf("macOS couldn't make the stripe: %v", err)
		}
		c.say("Checking the new stripe…")
		mount, size := "", int64(0)
		for range 20 { // the volume mounts a moment after diskutil is done
			nv, _ := d.listNow()
			for _, s := range nv.Stripes {
				if s.Name != name {
					continue
				}
				size = s.Size
				for _, vv := range s.Volumes {
					if vv.Mount != "" {
						mount = vv.Mount
					}
				}
			}
			if mount != "" {
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
		if mount == "" {
			return "", fmt.Errorf("the stripe %s was made, but its volume didn't appear: look in Disk Utility", name)
		}
		c.volume(mount)
		return fmt.Sprintf("%s is ready: %s from %d drives, at %s.", name, humanSize(size), len(ids), mount), nil
	})
}

// findAnyDrive finds a drive by its disk, a stripe's too.
func findAnyDrive(v DrivesView, id string) (DriveView, bool) {
	if dv, ok := findDrive(v.Drives, id); ok {
		return dv, true
	}
	for _, s := range v.Stripes {
		if dv, ok := findDrive(s.Members, id); ok {
			return dv, true
		}
	}
	return DriveView{}, false
}

func findDrive(list []DriveView, id string) (DriveView, bool) {
	for _, dv := range list {
		if dv.ID == id {
			return dv, true
		}
	}
	return DriveView{}, false
}

// volumeMounts are where the drives' volumes are mounted, or, for one that isn't now, where it is
// when it is: not if another drive of its name is there.
func volumeMounts(list []DriveView) []string {
	var out []string
	for _, dv := range list {
		for _, vv := range dv.Volumes {
			if vv.Mount != "" {
				out = append(out, vv.Mount)
			} else if at := "/Volumes/" + vv.Name; vv.Name != "" && !bigMounted(at) {
				out = append(out, at)
			}
		}
	}
	return out
}

// changed are those of the drives that aren't as they were (their keys): what diskutil erased before
// it gave up. One that can't be looked at now counts as it was, so nothing on it is forgotten.
func (d *DriveManager) changed(list []DriveView) (out []DriveView) {
	v, err := d.listNow()
	for _, dv := range list {
		if now, ok := findAnyDrive(v, dv.ID); err == nil && ok && stillThere(now, dv) && now.Key != dv.Key {
			out = append(out, dv)
		}
	}
	return out
}

// stillThere says whether what has a drive's disk number now is still that drive, whatever is on
// it: its size, name and place in the device tree.
func stillThere(now, was DriveView) bool {
	return now.Size == was.Size && now.Name == was.Name && now.Link.Bus == was.Link.Bus
}

// humanSize is a drive's size as macOS writes it (decimal: "4.0 TB").
func humanSize(n int64) string {
	switch {
	case n >= 1e12:
		return fmt.Sprintf("%.1f TB", float64(n)/1e12)
	case n >= 1e9:
		return fmt.Sprintf("%.0f GB", float64(n)/1e9)
	case n >= 1e6:
		return fmt.Sprintf("%.0f MB", float64(n)/1e6)
	}
	return fmt.Sprintf("%d bytes", n)
}

// ---------- copying a model ----------

// volumeAt finds the mounted volume at mount, and the stripe or drive it's on.
func volumeAt(v DrivesView, mount string) (VolumeView, string, bool) {
	var out VolumeView
	label, ok := "", false
	for _, s := range v.Stripes {
		for _, vv := range s.Volumes {
			if vv.Mount == mount && mount != "" {
				out, label, ok = vv, s.Name, true
			}
		}
	}
	for _, dv := range v.Drives {
		for _, vv := range dv.Volumes {
			if vv.Mount == mount && mount != "" {
				out, label, ok = vv, vv.Name, true
			}
		}
	}
	return out, label, ok
}

// CopyModel copies an engine's model (the copy it loads now) onto the volume at
// mount, checks it, and has the engine load that copy first from then on.
func (d *DriveManager) CopyModel(ctx context.Context, engineID, mount string) (*DriveJob, error) {
	v, err := d.listNow()
	if err != nil {
		return nil, err
	}
	var em *DriveEngine
	for i := range v.Engines {
		if v.Engines[i].ID == engineID {
			em = &v.Engines[i]
		}
	}
	if em == nil {
		return nil, fmt.Errorf("there's no engine called %s here", engineID)
	}
	if em.Path == "" {
		return nil, fmt.Errorf("%s's model isn't on any drive plugged in now", em.Name)
	}
	vol, label, ok := volumeAt(v, mount)
	if !ok {
		return nil, errors.New("that drive isn't mounted any more: look again")
	}
	files, total, err := modelFiles(em.Path)
	if err != nil {
		return nil, err
	}
	isDir := false
	if st, err := os.Stat(em.Path); err == nil && st.IsDir() {
		isDir = true
	}
	dst := filepath.Join(mount, modelRel(em.Path, isDir))
	spec, _ := d.app.engines.Spec(em.ID)
	if m := d.app.bigsOf().find(em.ID); m != nil && spec.Installed {
		for _, f := range m.besides(em.Path) {
			if st, err := os.Stat(f); err == nil {
				files, total = append(files, f), total+st.Size()
			}
		}
		dir, err := d.app.bigsOf().copyFolder(m, mount)
		if err != nil {
			return nil, fmt.Errorf("Chimera couldn't look at what's on %s: %v", label, err)
		}
		dst = filepath.Join(dir, filepath.Base(em.Path))
	}
	if dst == em.Path || inside(em.Path, mount) {
		return nil, fmt.Errorf("%s already loads its model from %s", em.Name, label)
	}
	items := copyItems(em.Path, dst, files, isDir)
	need := int64(0)
	for _, it := range items {
		need += it.Size
		if st, err := os.Stat(it.Dst); err == nil && st.Size() == it.Size {
			need -= it.Size // already there: checked, not copied
		}
	}
	if need > 0 && vol.Free < need+copyMargin(need) {
		return nil, fmt.Errorf("%s has %s free, and the model needs %s", label, humanSize(vol.Free), humanSize(need))
	}
	name, id, from := em.Name, em.ID, volumeLabel(em.Path)
	title := fmt.Sprintf("Copying %s from %s to %s", name, from, label)
	return d.begin("copy", title, true, func(ctx context.Context, c *jobCtl) (string, error) {
		c.volume(mount)
		c.say(fmt.Sprintf("%s in %s", humanSize(total), plural(len(items), "file")))
		started := time.Now()
		recopied, err := copyChecked(ctx, items, c.progress)
		if err != nil {
			if ctx.Err() != nil {
				return "Stopped: what was copied so far is removed again, and " + name + " loads from " + from + " as before.", err
			}
			return "", err
		}
		if err := d.app.engines.addCopy(id, spec.settingKey(), dst); err != nil {
			return "", err
		}
		extra := ""
		if recopied > 0 {
			extra = fmt.Sprintf(" %s read back wrong and copied again.", plural(recopied, "chunk"))
		}
		return fmt.Sprintf("%s now loads its model from %s: %s copied and checked in %s.%s The copy on %s stays, for when %s isn't plugged in.",
			name, label, humanSize(total), fmtSecs(time.Since(started).Seconds()), extra, from, label), nil
	})
}

// copyMargin is the room a copy leaves free on its drive: a gigabyte, less for a small model.
func copyMargin(need int64) int64 {
	return min(1<<30, max(64<<20, need/100))
}

var ggufSplitRe = regexp.MustCompile(`(?i)^(.*)-(\d{5})-of-(\d{5})\.gguf$`)

// modelFiles lists the files a model at path is: every piece of a split GGUF
// (name-00001-of-00010.gguf and its nine others), a folder's files (an MLX or
// safetensors model, hidden files left out), or the one file.
func modelFiles(path string) ([]string, int64, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, 0, err
	}
	var files []string
	var total int64
	if st.IsDir() {
		err := filepath.WalkDir(path, func(p string, de os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if p != path && strings.HasPrefix(de.Name(), ".") {
				if de.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if de.Type().IsRegular() {
				fi, err := de.Info()
				if err != nil {
					return err
				}
				files = append(files, p)
				total += fi.Size()
				if len(files) > 100000 {
					return errors.New("the model's folder has over 100,000 files")
				}
			}
			return nil
		})
		return files, total, err
	}
	if m := ggufSplitRe.FindStringSubmatch(filepath.Base(path)); m != nil {
		n, _ := strconv.Atoi(m[3])
		for i := 1; i <= n; i++ {
			p := filepath.Join(filepath.Dir(path), fmt.Sprintf("%s-%05d-of-%s.gguf", m[1], i, m[3]))
			fi, err := os.Stat(p)
			if err != nil {
				return nil, 0, fmt.Errorf("piece %d of %d of the model (%s) is missing", i, n, filepath.Base(p))
			}
			files = append(files, p)
			total += fi.Size()
		}
		return files, total, nil
	}
	return []string{path}, st.Size(), nil
}

// modelRel is where a model goes on another drive, below its top: as it is on
// the drive it's on now, else as it is under a "models" folder
// (~/models/DeepSeek-V4.1-Flash-1017/Q8_0/... as on EnvoyStripe), else in a
// folder named as the one it's in.
func modelRel(path string, dir bool) string {
	p := filepath.Clean(path)
	if strings.HasPrefix(p, "/Volumes/") {
		if parts := strings.SplitN(strings.TrimPrefix(p, "/Volumes/"), "/", 2); len(parts) == 2 && parts[1] != "" {
			return parts[1]
		}
	}
	segs := strings.Split(p, string(filepath.Separator))
	for i := len(segs) - 2; i >= 0; i-- {
		if strings.EqualFold(segs[i], "models") {
			return filepath.Join(segs[i+1:]...)
		}
	}
	if dir {
		return filepath.Base(p)
	}
	return filepath.Join(filepath.Base(filepath.Dir(p)), filepath.Base(p))
}

// copyItems pairs each of a model's files with where it goes.
func copyItems(src, dst string, files []string, dir bool) []*copyItem {
	var out []*copyItem
	for _, f := range files {
		to := filepath.Join(filepath.Dir(dst), filepath.Base(f))
		if dir {
			rel, _ := filepath.Rel(src, f)
			to = filepath.Join(dst, rel)
		}
		size := int64(0)
		if st, err := os.Stat(f); err == nil {
			size = st.Size()
		}
		out = append(out, &copyItem{Src: f, Dst: to, Size: size})
	}
	return out
}

// ---------- testing a drive's speed ----------

// TestSpeed measures how fast the volume at mount reads ("/" is the internal
// drive): random 8 MiB reads of the engines' model files on it, as InferSSD
// reads, or of a 4 GB test file it writes first when there are none.
func (d *DriveManager) TestSpeed(ctx context.Context, mount string) (*DriveJob, error) {
	v, err := d.listNow()
	if err != nil {
		return nil, err
	}
	var vol VolumeView
	label, ok := "", false
	if mount == "/" && v.Internal != nil {
		vol, label, ok = v.Internal.Volumes[0], "the internal drive", true
	} else {
		vol, label, ok = volumeAt(v, mount)
	}
	if !ok {
		return nil, errors.New("that drive isn't mounted any more: look again")
	}
	var files []string
	for _, mh := range vol.Models {
		if fs, _, err := modelFiles(mh.Path); err == nil {
			files = append(files, fs...)
		}
	}
	files = bigFiles(files)
	if len(files) == 0 && mount == "/" {
		files = bigFiles(ollamaBlobs())
	}
	busy := ""
	for _, e := range v.Engines {
		if e.Running && inside(e.From, mount) {
			busy = e.Name
		}
	}
	title := "Testing how fast " + label + " reads"
	return d.begin("test", title, true, func(ctx context.Context, c *jobCtl) (string, error) {
		c.volume(mount)
		res := SpeedResult{At: time.Now().Format(time.RFC3339), Busy: busy}
		if len(files) > 0 {
			var n int64
			for _, f := range files {
				if st, err := os.Stat(f); err == nil {
					n += st.Size()
				}
			}
			c.say(fmt.Sprintf("Reading random 8 MB pieces of %s (%s), skipping the memory cache…", plural(len(files), "file"), humanSize(n)))
			r, read, err := readSpeed(ctx, files, speedReadFor)
			if err != nil {
				return "", err
			}
			res.Read, res.How = r, fmt.Sprintf("random 8 MB reads of the model's files, %s in %s", humanSize(read), fmtSecs(speedReadFor.Seconds()))
		} else {
			dir := mount
			if mount == "/" {
				dir = d.app.dataDir
			}
			size := speedTestFile
			if vol.Free > 0 && vol.Free/4 < size {
				size = vol.Free / 4 / copyIO * copyIO
			}
			if size < 64<<20 {
				return "", fmt.Errorf("%s is too full to test (it needs %s free)", label, humanSize(256<<20))
			}
			path := filepath.Join(dir, ".chimera-speed-test")
			defer os.Remove(path)
			c.say(fmt.Sprintf("Writing a %s test file…", humanSize(size)))
			w, err := writeSpeed(ctx, path, size)
			if err != nil {
				return "", err
			}
			c.say("Reading it back in random 8 MB pieces, skipping the memory cache…")
			r, _, err := readSpeed(ctx, []string{path}, speedReadFor*3/4)
			if err != nil {
				return "", err
			}
			res.Read, res.Write, res.How = r, w, fmt.Sprintf("a %s test file, written and read back", humanSize(size))
		}
		d.saveSpeed(speedKey(vol), res)
		line := fmt.Sprintf("%s reads %s", capFirst(label), gbs(res.Read))
		if res.Write > 0 {
			line += fmt.Sprintf(" and writes %s", gbs(res.Write))
		}
		line += "."
		if v.Internal != nil && mount != "/" {
			if r := v.Internal.Volumes[0].Speed; r != nil && r.Read > 0 {
				line += fmt.Sprintf(" That's %.1f× the internal drive (%s).", res.Read/r.Read, gbs(r.Read))
			}
		}
		if busy != "" {
			line += " " + busy + " was reading from it meanwhile, so it's lower than it would be."
		}
		return line, nil
	})
}

func gbs(bps float64) string { return fmt.Sprintf("%.1f GB/s", bps/1e9) }

func capFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func bigFiles(files []string) []string {
	var out []string
	for _, f := range files {
		if st, err := os.Stat(f); err == nil && st.Mode().IsRegular() && st.Size() >= 1<<30 {
			out = append(out, f)
		}
	}
	return out
}

// ollamaBlobs are Ollama's model files (big ones, on the internal drive).
func ollamaBlobs() []string {
	dirs := storeDirs()
	if len(dirs) == 0 {
		return nil
	}
	dir := dirs[0]
	ents, _ := os.ReadDir(filepath.Join(dir, "blobs"))
	var out []string
	for _, e := range ents {
		out = append(out, filepath.Join(dir, "blobs", e.Name()))
		if len(out) >= 64 {
			break
		}
	}
	return out
}

func (d *DriveManager) saveSpeed(key string, r SpeedResult) {
	d.mu.Lock()
	m := map[string]SpeedResult{}
	for k, v := range d.speeds {
		m[k] = v
	}
	m[key] = r
	d.speeds = m
	b, _ := json.MarshalIndent(m, "", "  ")
	d.mu.Unlock()
	_ = writeFileAtomic(d.tests, b)
}

// ---------- mounting, ejecting, taking apart ----------

// target finds a stripe (by its UUID) or a drive (by its disk), checking its key.
func target(v DrivesView, stripe, drive, key string) (*StripeView, *DriveView, error) {
	if stripe != "" {
		for i := range v.Stripes {
			if s := &v.Stripes[i]; s.UUID == stripe {
				if key != "" && s.Key != key {
					return nil, nil, errors.New("that stripe changed since you looked (a drive was unplugged or swapped): look again")
				}
				return s, nil, nil
			}
		}
		return nil, nil, errors.New("that stripe isn't plugged in any more")
	}
	if dv, ok := findDrive(v.Drives, drive); ok {
		if key != "" && dv.Key != key {
			return nil, nil, errors.New("that drive changed since you looked (it was unplugged or swapped): look again")
		}
		return nil, &dv, nil
	}
	return nil, nil, errors.New("that drive isn't plugged in any more")
}

// readingFrom lists the engines running from any of the volumes.
func readingFrom(v DrivesView, vols []VolumeView) []string {
	var out []string
	for _, e := range v.Engines {
		if !e.Running {
			continue
		}
		for _, vv := range vols {
			if vv.Mount != "" && inside(e.From, vv.Mount) {
				out = appendNew(out, e.ID)
			}
		}
	}
	return out
}

// errEnginesReading: the drive can't be let go while an engine reads from it;
// the window asks whether to stop them.
type errEnginesReading struct {
	ids, names []string
	what       string
}

func (e errEnginesReading) Error() string {
	return fmt.Sprintf("%s is reading its model from %s", strings.Join(e.names, " and "), e.what)
}

func (d *DriveManager) checkReading(v DrivesView, vols []VolumeView, what string, stop bool) error {
	ids := readingFrom(v, vols)
	if len(ids) == 0 {
		return nil
	}
	if !stop {
		var names []string
		for _, id := range ids {
			names = append(names, d.app.engines.Name(id))
		}
		return errEnginesReading{ids: ids, names: names, what: what}
	}
	for _, id := range ids {
		d.app.engines.Stop(id)
	}
	return nil
}

// Eject unmounts a stripe or a drive so it can be unplugged: the stripe's
// volume, then each of its drives. With stop, engines reading from it are
// stopped first.
func (d *DriveManager) Eject(ctx context.Context, stripe, drive, key string, stop bool) (*DriveJob, error) {
	v, err := d.listNow()
	if err != nil {
		return nil, err
	}
	s, dv, err := target(v, stripe, drive, key)
	if err != nil {
		return nil, err
	}
	var vols []VolumeView
	name, n := "", 1
	var disks []string
	if s != nil {
		vols, name, n = s.Volumes, s.Name, len(s.Members)
		if s.Device != "" {
			disks = append(disks, s.Device)
		}
		for _, m := range s.Members {
			disks = append(disks, m.ID)
		}
	} else {
		vols, name = dv.Volumes, dv.Name
		if len(vols) == 1 && vols[0].Name != "" {
			name = vols[0].Name
		}
		disks = []string{dv.ID}
	}
	if err := d.checkReading(v, vols, name, stop); err != nil {
		return nil, err
	}
	return d.begin("eject", "Ejecting "+name, false, func(_ context.Context, c *jobCtl) (string, error) {
		dctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		defer d.app.bigsOf().hold(mounted(vols))() // a big model on its way there waits until it's back
		for _, disk := range disks {
			c.say("Ejecting " + disk + "…")
			if err := driveDo(dctx, func(l string) { c.say(l) }, "eject", disk); err != nil {
				return "", fmt.Errorf("macOS couldn't eject %s: %v (is a file on it open in another app?)", name, err)
			}
		}
		if s != nil {
			return fmt.Sprintf("%s is ejected: you can unplug its %s now. Plug them all back in and it comes back by itself.", name, plural(n, "drive")), nil
		}
		return name + " is ejected: you can unplug it now.", nil
	})
}

// Mount mounts a stripe's volume (one that came back online without it).
func (d *DriveManager) Mount(ctx context.Context, stripe string) (*DriveJob, error) {
	v, err := d.listNow()
	if err != nil {
		return nil, err
	}
	s, _, err := target(v, stripe, "", "")
	if err != nil {
		return nil, err
	}
	if s.Device == "" {
		return nil, fmt.Errorf("%s isn't online: plug in all its drives first", s.Name)
	}
	dev, name := s.Device, s.Name
	return d.begin("mount", "Mounting "+name, false, func(_ context.Context, c *jobCtl) (string, error) {
		dctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if err := driveDo(dctx, func(l string) { c.say(l) }, "mountDisk", dev); err != nil {
			return "", fmt.Errorf("macOS couldn't mount %s: %v", name, err)
		}
		return name + " is mounted.", nil
	})
}

// Split takes a stripe apart: the stripe is deleted (everything on it is lost)
// and each of its drives erased into an empty APFS drive of its own, named
// after the stripe ("EnvoyStripe 1", "EnvoyStripe 2").
func (d *DriveManager) Split(ctx context.Context, stripe, key string, stop bool) (*DriveJob, error) {
	v, err := d.listNow()
	if err != nil {
		return nil, err
	}
	s, _, err := target(v, stripe, "", key)
	if err != nil {
		return nil, err
	}
	if s.Status != "Online" || s.Missing > 0 {
		return nil, fmt.Errorf("%s isn't whole (%s): plug in all its drives first", s.Name, strings.ToLower(s.Status))
	}
	if err := d.checkReading(v, s.Volumes, s.Name, stop); err != nil {
		return nil, err
	}
	members := append([]DriveView(nil), s.Members...)
	uuid, name := s.UUID, s.Name
	mounts := volumeMounts([]DriveView{{Volumes: s.Volumes}})
	return d.begin("split", "Taking "+name+" apart", false, func(_ context.Context, c *jobCtl) (string, error) {
		dctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		c.say("Deleting the stripe…")
		defer d.app.bigsOf().hold(mounts)() // a big model on its way there has a file open, and macOS won't unmount it then
		err := driveDo(dctx, func(l string) { c.say(l) }, "appleRAID", "delete", uuid)
		if err == nil || len(d.changed(members)) > 0 { // or it's as it was, with everything on it
			d.app.engines.DropCopiesUnder(mounts)
			d.app.bigsOf().erased(mounts)
		}
		if err != nil {
			return "", fmt.Errorf("macOS couldn't take %s apart: %v", name, err)
		}
		var made []string
		for i, m := range members {
			nv, err := d.listNow()
			if err != nil {
				return "", fmt.Errorf("%s was taken apart, but %v", name, err)
			}
			dv, ok := findDrive(nv.Drives, m.ID)
			if !ok || !stillThere(dv, m) {
				return "", fmt.Errorf("%s was taken apart, but %s isn't where it was: erase it in Disk Utility", name, m.ID)
			}
			label := fmt.Sprintf("%s %d", name, i+1)
			c.say("Erasing " + m.ID + " as " + label + "…")
			if err := driveDo(dctx, func(l string) { c.say(l) }, "eraseDisk", "APFS", label, "GPT", m.ID); err != nil {
				return "", fmt.Errorf("%s was taken apart, but erasing %s failed: %v", name, m.ID, err)
			}
			made = append(made, label)
		}
		return fmt.Sprintf("%s is taken apart: its drives are now %s, empty.", name, strings.Join(made, " and ")), nil
	})
}

// runDrivesCLI prints what the Models page shows of the drives (chimera --drives).
func runDrivesCLI(dataDir string) int {
	a := &App{dataDir: dataDir, subs: map[chan struct{}]struct{}{}, quit: make(chan struct{})}
	a.engines = NewEngineManager(a, dataDir)
	a.drives = NewDriveManager(a, dataDir)
	_, _ = a.drives.listNow()
	time.Sleep(2500 * time.Millisecond) // the Thunderbolt buses come in the background
	v, err := a.drives.listNow()
	b, _ := json.MarshalIndent(v, "", "  ")
	fmt.Println(string(b))
	if err != nil {
		fmt.Fprintln(os.Stderr, "drives:", err)
		return 1
	}
	return 0
}

// ---------- the API ----------

func (a *App) driveRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/drives", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, a.drives.List(r.Context(), r.URL.Query().Get("fresh") == "1"))
	})
	reply := func(w http.ResponseWriter, j *DriveJob, err error) {
		var reading errEnginesReading
		var busy errDriveBusy
		switch {
		case errors.As(err, &reading):
			writeJSON(w, 409, map[string]any{"error": capFirst(err.Error()) + ".", "engines": reading.names})
		case errors.As(err, &busy):
			writeErr(w, 409, busy.title+" is still going: wait for it, or stop it first.")
		case err != nil:
			writeErr(w, 400, capFirst(err.Error())+".")
		default:
			writeJSON(w, 200, j)
		}
	}
	guard := func(w http.ResponseWriter) bool {
		if !drivesSupported() {
			writeErr(w, 501, "Setting up drives works on macOS for now.")
			return false
		}
		return true
	}
	mux.HandleFunc("POST /api/drives/stripe", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Name   string      `json:"name"`
			Drives []drivePick `json:"drives"`
			Erase  bool        `json:"erase"`
		}
		if !guard(w) {
			return
		}
		if err := readJSON(r, &req, 1<<14); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		if !req.Erase {
			writeErr(w, 400, "Making a stripe erases its drives: say so (erase)")
			return
		}
		j, err := a.drives.MakeStripe(r.Context(), req.Name, req.Drives)
		reply(w, j, err)
	})
	mux.HandleFunc("POST /api/drives/copy", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Engine string `json:"engine"`
			To     string `json:"to"`
		}
		if !guard(w) {
			return
		}
		if err := readJSON(r, &req, 1<<12); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		j, err := a.drives.CopyModel(r.Context(), req.Engine, req.To)
		reply(w, j, err)
	})
	mux.HandleFunc("POST /api/drives/test", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Mount string `json:"mount"`
		}
		if !guard(w) {
			return
		}
		if err := readJSON(r, &req, 1<<12); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		j, err := a.drives.TestSpeed(r.Context(), req.Mount)
		reply(w, j, err)
	})
	mux.HandleFunc("POST /api/drives/eject", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Stripe, Drive, Key string
			Stop               bool
		}
		if !guard(w) {
			return
		}
		if err := readJSON(r, &req, 1<<12); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		j, err := a.drives.Eject(r.Context(), req.Stripe, req.Drive, req.Key, req.Stop)
		reply(w, j, err)
	})
	mux.HandleFunc("POST /api/drives/mount", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Stripe string }
		if !guard(w) {
			return
		}
		if err := readJSON(r, &req, 1<<12); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		j, err := a.drives.Mount(r.Context(), req.Stripe)
		reply(w, j, err)
	})
	mux.HandleFunc("POST /api/drives/split", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Stripe, Key string
			Erase, Stop bool
		}
		if !guard(w) {
			return
		}
		if err := readJSON(r, &req, 1<<12); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		if !req.Erase {
			writeErr(w, 400, "Taking a stripe apart erases it: say so (erase)")
			return
		}
		j, err := a.drives.Split(r.Context(), req.Stripe, req.Key, req.Stop)
		reply(w, j, err)
	})
	mux.HandleFunc("POST /api/drives/stop", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]bool{"ok": a.drives.Stop()})
	})
	mux.HandleFunc("POST /api/drives/dismiss", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID int `json:"id"`
		}
		_ = readJSON(r, &req, 1<<10)
		a.drives.Dismiss(req.ID)
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
}
