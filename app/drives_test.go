package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// A pretend Mac's disks for the drives tests: diskutil and system_profiler
// answer from these, and the commands that change disks change them, so no
// test here asks a real disk anything (TestRealStripeOnDiskImages, which you
// opt into, uses disk images).
type fakeDisks struct {
	mu    sync.Mutex
	all   duList
	ext   []string
	raid  duRAIDList
	infos map[string]duInfo
	tb    []byte
	did   [][]string                // the commands that change disks, in order
	do    func(args []string) error // what one does (called with mu held)
}

func (f *fakeDisks) install(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("the drives are set up on macOS only")
	}
	oldJ, oldD, oldM := driveJSON, driveDo, bigMounted
	t.Cleanup(func() { driveJSON, driveDo, bigMounted = oldJ, oldD, oldM })
	bigMounted = func(mount string) bool { return !strings.HasPrefix(mount, "/Volumes/") && oldM(mount) } // no real drive's place
	driveJSON = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		cmd := strings.Join(append([]string{name}, args...), " ")
		switch {
		case cmd == "diskutil list -plist":
			return json.Marshal(f.all)
		case cmd == "diskutil list -plist external physical":
			l := duList{WholeDisks: f.ext}
			for _, d := range f.all.AllDisksAndPartitions {
				if slices.Contains(f.ext, d.DeviceIdentifier) {
					l.AllDisksAndPartitions = append(l.AllDisksAndPartitions, d)
				}
			}
			return json.Marshal(l)
		case cmd == "diskutil appleRAID list -plist":
			return json.Marshal(f.raid)
		case cmd == "diskutil info -plist /":
			return json.Marshal(duInfo{DeviceIdentifier: "disk3s1s1", APFSPhysicalStores: []duStore{{Store: "disk0s2"}}})
		case strings.HasPrefix(cmd, "diskutil info -plist "):
			if in, ok := f.infos[args[2]]; ok {
				return json.Marshal(in)
			}
			return nil, fmt.Errorf("no disk %s", args[2])
		case name == "system_profiler":
			return f.tb, nil
		}
		return nil, fmt.Errorf("the test didn't expect %s", cmd)
	}
	driveDo = func(ctx context.Context, line func(string), args ...string) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.did = append(f.did, append([]string(nil), args...))
		line("Started RAID operation")
		if f.do != nil {
			return f.do(args)
		}
		return nil
	}
}

func (f *fakeDisks) commands() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]string(nil), f.did...)
}

func (f *fakeDisks) disk(id string) *duDisk {
	for i := range f.all.AllDisksAndPartitions {
		if f.all.AllDisksAndPartitions[i].DeviceIdentifier == id {
			return &f.all.AllDisksAndPartitions[i]
		}
	}
	return nil
}

func (f *fakeDisks) drop(ids ...string) {
	var keep []duDisk
	for _, d := range f.all.AllDisksAndPartitions {
		if !slices.Contains(ids, d.DeviceIdentifier) {
			keep = append(keep, d)
		}
	}
	f.all.AllDisksAndPartitions = keep
}

const tb2TB = 2000398934016

func tree(bus int) string {
	return fmt.Sprintf("IODeviceTree:/arm-io@10F00000/apciec%d@30000000/pcic%d-bridge@0/pci-bridge@0/pci-bridge@0/pci15b7,5030@0/IONVMeController", bus, bus)
}

// studioDisks is the Studio as it is on Nov 11, plus a few more drives: the
// internal SSD (disk0, the startup disk), EnvoyStripe (disk4 and disk5 on
// Thunderbolt buses 5 and 4, the set disk6, its volume in container disk7), a
// USB drive (disk8, volume T7 with 100 GB on it), an Envoy left from a stripe
// that was taken apart (disk10) and a drive with a camera card's ExFAT volume
// (disk11), both through one dock on bus 0, the drive Chimera's data folder is
// on (disk12) and the one drive of a stripe whose other drive isn't plugged
// in (disk13, OldStripe, on bus 1). Mount points are folders under root.
func studioDisks(root, dataDir string) *fakeDisks {
	mnt := func(name string) string {
		p := filepath.Join(root, "Volumes", name)
		_ = os.MkdirAll(p, 0o755)
		return p
	}
	f := &fakeDisks{infos: map[string]duInfo{}}
	f.all.AllDisksAndPartitions = []duDisk{
		{DeviceIdentifier: "disk0", Size: 4002222325760, Content: "GUID_partition_scheme", Partitions: []duPart{
			{DeviceIdentifier: "disk0s1", Content: "Apple_APFS_ISC", DiskUUID: "I1", Size: 524288000},
			{DeviceIdentifier: "disk0s2", Content: "Apple_APFS", DiskUUID: "I2", Size: 3996329328640}}},
		{DeviceIdentifier: "disk3", Size: 3996329328640, Content: "Apple_APFS_Container", APFSPhysicalStores: []duStore{{DeviceIdentifier: "disk0s2"}},
			APFSVolumes: []duVol{{DeviceIdentifier: "disk3s1s1", VolumeName: "Macintosh HD", MountPoint: "/", CapacityInUse: 12e9},
				{DeviceIdentifier: "disk3s5", VolumeName: "Data", MountPoint: "/System/Volumes/Data", CapacityInUse: 3.6e12}}},
		{DeviceIdentifier: "disk4", Size: tb2TB, Content: "GUID_partition_scheme", Partitions: []duPart{
			{DeviceIdentifier: "disk4s1", Content: "EFI", DiskUUID: "A1", VolumeName: "EFI", Size: 209715200},
			{DeviceIdentifier: "disk4s2", Content: "Apple_RAID", DiskUUID: "A2", Size: 2000054960128},
			{DeviceIdentifier: "disk4s3", Content: "Apple_Boot", DiskUUID: "A3", VolumeName: "Boot OS X", Size: 134217728}}},
		{DeviceIdentifier: "disk5", Size: tb2TB, Content: "GUID_partition_scheme", Partitions: []duPart{
			{DeviceIdentifier: "disk5s1", Content: "EFI", DiskUUID: "B1", VolumeName: "EFI", Size: 209715200},
			{DeviceIdentifier: "disk5s2", Content: "Apple_RAID", DiskUUID: "B2", Size: 2000054960128},
			{DeviceIdentifier: "disk5s3", Content: "Apple_Boot", DiskUUID: "B3", VolumeName: "Boot OS X", Size: 134217728}}},
		{DeviceIdentifier: "disk6", Size: 4000109887488, Content: "Apple_APFS"},
		{DeviceIdentifier: "disk7", Size: 4000109887488, Content: "Apple_APFS_Container", APFSPhysicalStores: []duStore{{DeviceIdentifier: "disk6"}},
			APFSVolumes: []duVol{{DeviceIdentifier: "disk7s1", VolumeName: "EnvoyStripe", MountPoint: mnt("EnvoyStripe"), CapacityInUse: 507955408896}}},
		{DeviceIdentifier: "disk8", Size: 1000204886016, Content: "GUID_partition_scheme", Partitions: []duPart{
			{DeviceIdentifier: "disk8s1", Content: "EFI", DiskUUID: "C1", Size: 209715200},
			{DeviceIdentifier: "disk8s2", Content: "Apple_APFS", DiskUUID: "C2", Size: 999995129856}}},
		{DeviceIdentifier: "disk9", Size: 999995129856, Content: "Apple_APFS_Container", APFSPhysicalStores: []duStore{{DeviceIdentifier: "disk8s2"}},
			APFSVolumes: []duVol{{DeviceIdentifier: "disk9s1", VolumeName: "T7", MountPoint: mnt("T7"), CapacityInUse: 100e9}}},
		{DeviceIdentifier: "disk10", Size: tb2TB, Content: "GUID_partition_scheme", Partitions: []duPart{
			{DeviceIdentifier: "disk10s1", Content: "EFI", DiskUUID: "D1", Size: 209715200},
			{DeviceIdentifier: "disk10s2", Content: "Apple_RAID_Offline", DiskUUID: "D2", Size: 2000054960128}}},
		{DeviceIdentifier: "disk11", Size: tb2TB, Content: "GUID_partition_scheme", Partitions: []duPart{
			{DeviceIdentifier: "disk11s1", Content: "EFI", DiskUUID: "E1", Size: 209715200},
			{DeviceIdentifier: "disk11s2", Content: "Microsoft Basic Data", DiskUUID: "E2", VolumeName: "CAMERA", MountPoint: mnt("CAMERA"), Size: 2000054960128}}},
		{DeviceIdentifier: "disk12", Size: 500107862016, Content: "GUID_partition_scheme", Partitions: []duPart{
			{DeviceIdentifier: "disk12s1", Content: "Apple_HFS", DiskUUID: "F1", VolumeName: "Work", MountPoint: filepath.Dir(dataDir), Size: 500107862016}}},
		{DeviceIdentifier: "disk13", Size: tb2TB, Content: "GUID_partition_scheme", Partitions: []duPart{
			{DeviceIdentifier: "disk13s2", Content: "Apple_RAID", DiskUUID: "G2", Size: 2000054960128}}},
	}
	f.ext = []string{"disk4", "disk5", "disk8", "disk10", "disk11", "disk12", "disk13"}
	envoy := func(id string, bus int) duInfo {
		return duInfo{DeviceIdentifier: id, MediaName: "OWC Aura Ultra IV 2TB", BusProtocol: "PCI-Express", VirtualOrPhysical: "Physical", SolidState: true, DeviceTreePath: tree(bus), Size: tb2TB}
	}
	f.infos["disk0"] = duInfo{DeviceIdentifier: "disk0", MediaName: "APPLE SSD AP4096Z", BusProtocol: "Apple Fabric", VirtualOrPhysical: "Physical", Internal: true, SolidState: true}
	f.infos["disk4"], f.infos["disk5"] = envoy("disk4", 5), envoy("disk5", 4)
	f.infos["disk8"] = duInfo{DeviceIdentifier: "disk8", MediaName: "Samsung PSSD T7", BusProtocol: "USB", VirtualOrPhysical: "Physical", SolidState: true, DeviceTreePath: "IODeviceTree:/arm-io@10F00000/usb-drd1@2280000/usb-drd1-port-hs@01100000"}
	f.infos["disk10"], f.infos["disk11"] = envoy("disk10", 0), envoy("disk11", 0)
	f.infos["disk12"] = duInfo{DeviceIdentifier: "disk12", MediaName: "Crucial X9", BusProtocol: "USB", VirtualOrPhysical: "Physical", SolidState: true}
	f.infos["disk13"] = envoy("disk13", 1)
	f.raid.Sets = []duRAID{{Name: "EnvoyStripe", UUID: "ACCA63FF-8276-4620-96A1-4E07D0A1CB71", BSD: "disk6", Status: "Online", Level: "Stripe", Size: 4000109887488},
		{Name: "OldStripe", UUID: "0FF11E00-0000-4000-8000-000000000001", Status: "Offline", Level: "Stripe", Size: 4000109887488}}
	f.raid.Sets[0].Members = append(f.raid.Sets[0].Members, struct {
		UUID   string `json:"AppleRAIDMemberUUID"`
		BSD    string `json:"BSD Name"`
		Status string `json:"MemberStatus"`
	}{"B2", "disk5s2", "Online"}, struct {
		UUID   string `json:"AppleRAIDMemberUUID"`
		BSD    string `json:"BSD Name"`
		Status string `json:"MemberStatus"`
	}{"A2", "disk4s2", "Online"})
	f.raid.Sets[1].Members = append(f.raid.Sets[1].Members, struct {
		UUID   string `json:"AppleRAIDMemberUUID"`
		BSD    string `json:"BSD Name"`
		Status string `json:"MemberStatus"`
	}{"G2", "disk13s2", "Online"}, struct {
		UUID   string `json:"AppleRAIDMemberUUID"`
		BSD    string `json:"BSD Name"`
		Status string `json:"MemberStatus"`
	}{UUID: "G9"})
	f.tb = []byte(`{"SPThunderboltDataType":[
	 {"_name":"thunderboltusb4_bus_5","_items":[{"_name":"Envoy Ultra","device_name_key":"Envoy Ultra","vendor_name_key":"Other World Computing","receptacle_upstream_ambiguous_tag":{"current_speed_key":"80 Gb/s"}}],"receptacle_1_tag":{"current_speed_key":"80 Gb/s"}},
	 {"_name":"thunderboltusb4_bus_4","_items":[{"_name":"Envoy Ultra","device_name_key":"Envoy Ultra","vendor_name_key":"Other World Computing","receptacle_upstream_ambiguous_tag":{"current_speed_key":"80 Gb/s"}}],"receptacle_1_tag":{"current_speed_key":"80 Gb/s"}},
	 {"_name":"thunderboltusb4_bus_3","_items":[{"_name":"Thunderbolt Display","device_name_key":"Thunderbolt Display","vendor_name_key":"Apple Inc.","receptacle_upstream_ambiguous_tag":{"current_speed_key":"10 Gb/s"}}],"receptacle_1_tag":{"current_speed_key":"10 Gb/s"}},
	 {"_name":"thunderboltusb4_bus_1","_items":[{"_name":"Envoy Express","device_name_key":"Envoy Express","vendor_name_key":"Other World Computing","receptacle_upstream_ambiguous_tag":{"current_speed_key":"40 Gb/s"}}]},
	 {"_name":"thunderboltusb4_bus_0","_items":[{"_name":"Thunderbolt Dock","device_name_key":"Thunderbolt Dock","vendor_name_key":"OWC","receptacle_upstream_ambiguous_tag":{"current_speed_key":"40 Gb/s"},
	   "_items":[{"_name":"Envoy Ultra","device_name_key":"Envoy Ultra","vendor_name_key":"Other World Computing","receptacle_upstream_ambiguous_tag":{"current_speed_key":"40 Gb/s"}}]}]},
	 {"_name":"thunderboltusb4_bus_2","receptacle_1_tag":{"current_speed_key":"Up to 120 Gb/s","receptacle_status_key":"receptacle_no_devices_connected"}}]}`)
	return f
}

// testDriveApp is an App with the drives and an engine whose model is split in
// three pieces under root/models (the internal drive, as far as the drives
// can tell).
func testDriveApp(t *testing.T, root string) (*App, []string) {
	t.Helper()
	oldFor, oldFile := speedReadFor, speedTestFile
	speedReadFor, speedTestFile = 400*time.Millisecond, 64<<20
	t.Cleanup(func() { speedReadFor, speedTestFile = oldFor, oldFile })
	dataDir := filepath.Join(root, "Volumes", "Work", "Chimera")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pieces := makeModel(t, filepath.Join(root, "models", "Big-Model", "Q8_0"), "big", 5<<20+1, 130<<20+17, 4097)
	spec := []map[string]any{{"id": "big", "name": "Big Model", "command": []string{"/bin/sleep", "600"}, "port": 59997,
		"model_paths": []string{filepath.Join(root, "Volumes", "Away", "Big-Model", "Q8_0", filepath.Base(pieces[0])), pieces[0]}}}
	b, _ := json.Marshal(spec)
	if err := os.WriteFile(filepath.Join(dataDir, "engines.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	a := &App{dataDir: dataDir, subs: map[chan struct{}]struct{}{}, quit: make(chan struct{})}
	a.engines = NewEngineManager(a, dataDir)
	a.drives = NewDriveManager(a, dataDir)
	return a, pieces
}

// makeModel writes a split GGUF's pieces of these sizes, random bytes.
func makeModel(t *testing.T, dir, name string, sizes ...int64) []string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	r := rand.New(rand.NewPCG(7, uint64(len(sizes))))
	var out []string
	for i, n := range sizes {
		b := make([]byte, n)
		for k := 0; k < len(b); k += 8 {
			v := r.Uint64()
			for i := 0; i < 8 && k+i < len(b); i++ {
				b[k+i] = byte(v >> (8 * i))
			}
		}
		p := filepath.Join(dir, fmt.Sprintf("%s-%05d-of-%05d.gguf", name, i+1, len(sizes)))
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

func waitJob(t *testing.T, d *DriveManager, id int) DriveJob {
	t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		if j := d.Job(); j != nil && j.ID == id && j.State != "running" {
			return *j
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("job %d didn't finish: %+v", id, d.Job())
	return DriveJob{}
}

// listWithBuses lists the drives once the Thunderbolt buses are in (they're read in the background).
func listWithBuses(t *testing.T, d *DriveManager) DrivesView {
	t.Helper()
	ctx := context.Background()
	d.List(ctx, true)
	for range 100 {
		d.mu.Lock()
		ok := d.tb != nil && !d.tbBusy
		d.mu.Unlock()
		if ok {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	return d.List(ctx, true)
}

func mustSameBytes(t *testing.T, a, b string) {
	t.Helper()
	x, err := os.ReadFile(a)
	if err != nil {
		t.Fatal(err)
	}
	y, err := os.ReadFile(b)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(x, y) {
		t.Fatalf("%s and %s differ", a, b)
	}
}

func TestThunderboltBusesFromSystemProfiler(t *testing.T) {
	f := studioDisks(t.TempDir(), t.TempDir())
	tb := parseThunderbolt(f.tb)
	if len(tb) != 6 {
		t.Fatalf("buses: %+v", tb)
	}
	if d := tb[4].Devices; len(d) != 1 || d[0].Name != "Envoy Ultra" || gbps(d[0].Speed) != 80 {
		t.Fatalf("bus 4: %+v", d)
	}
	if d := tb[0].Devices; len(d) != 2 || d[0].Name != "Thunderbolt Dock" || d[1].Name != "Envoy Ultra" {
		t.Fatalf("bus 0 (a dock with a drive behind it): %+v", d)
	}
	if len(tb[2].Devices) != 0 || gbps("Up to 120 Gb/s") != 0 {
		t.Fatalf("an empty port isn't a link: %+v", tb[2])
	}
	if parseThunderbolt([]byte("not json")) != nil {
		t.Fatal("garbage gave buses")
	}
}

func TestTheDrivesPageListsStripesDrivesAndWhyNot(t *testing.T) {
	root := t.TempDir()
	a, pieces := testDriveApp(t, root)
	f := studioDisks(root, a.dataDir)
	f.install(t)
	v := listWithBuses(t, a.drives)
	if !v.Supported || v.Error != "" {
		t.Fatalf("%+v", v)
	}

	// EnvoyStripe: its two drives, on their own buses at 80 Gb/s, and its volume.
	if len(v.Stripes) != 2 {
		t.Fatalf("stripes: %+v", v.Stripes)
	}
	es := v.Stripes[0]
	if es.Name != "EnvoyStripe" || es.Status != "Online" || es.Device != "disk6" || len(es.Members) != 2 || es.Missing != 0 {
		t.Fatalf("EnvoyStripe: %+v", es)
	}
	if m := es.Members[0]; m.ID != "disk5" || m.Link.Kind != "Thunderbolt" || m.Link.Bus != 4 || m.Link.Gbps != 80 || m.Link.Device != "Envoy Ultra" || m.CanStripe {
		t.Fatalf("its first drive: %+v", m)
	}
	if len(es.Volumes) != 1 || es.Volumes[0].Name != "EnvoyStripe" || es.Volumes[0].Used != 507955408896 {
		t.Fatalf("its volume: %+v", es.Volumes)
	}
	// OldStripe has one drive of two: offline, and that drive can't be picked.
	if old := v.Stripes[1]; old.Name != "OldStripe" || old.Status != "Offline" || old.Missing != 1 || len(old.Members) != 1 || old.Members[0].Why != "it's in the stripe OldStripe" {
		t.Fatalf("OldStripe: %+v", old)
	}

	// The drives that aren't in a stripe, in disk order, and why some can't go into one.
	var ids []string
	byID := map[string]DriveView{}
	for _, d := range v.Drives {
		ids = append(ids, d.ID)
		byID[d.ID] = d
	}
	if want := []string{"disk8", "disk10", "disk11", "disk12"}; !slices.Equal(ids, want) {
		t.Fatalf("drives %v, want %v", ids, want)
	}
	if d := byID["disk8"]; !d.CanStripe || d.Link.Kind != "USB" || d.Link.Bus != -1 || len(d.Volumes) != 1 || d.Volumes[0].Name != "T7" || d.Volumes[0].Used != 100e9 {
		t.Fatalf("the USB drive: %+v", d)
	}
	if d := byID["disk10"]; !d.CanStripe || !strings.Contains(d.Note, "taken apart") || len(d.Volumes) != 0 {
		t.Fatalf("the drive left from a stripe: %+v", d)
	}
	if d := byID["disk11"]; !d.CanStripe || d.Link.Bus != 0 || d.Link.Speed != "40 Gb/s" || d.Link.Shared != 1 || d.Volumes[0].Name != "CAMERA" {
		t.Fatalf("the drive behind the dock: %+v", d)
	}
	if d := byID["disk12"]; d.CanStripe || d.Why != "Chimera's own files are on it" {
		t.Fatalf("the drive Chimera's folder is on: %+v", d)
	}

	// The internal drive, and where the engine's model is: on it, and on a drive that isn't plugged in.
	if v.Internal == nil || v.Internal.Name != "APPLE SSD AP4096Z" || len(v.Internal.Volumes) != 1 || v.Internal.Volumes[0].Mount != "/" {
		t.Fatalf("internal: %+v", v.Internal)
	}
	if ms := v.Internal.Volumes[0].Models; len(ms) != 1 || ms[0].Engine != "big" || !ms[0].Loads || ms[0].Bytes != 5<<20+1+130<<20+17+4097 {
		t.Fatalf("the model on the internal drive: %+v", ms)
	}
	if len(v.Engines) != 1 || v.Engines[0].Path != pieces[0] || v.Engines[0].Files != 3 || v.Engines[0].Where != "the internal drive" {
		t.Fatalf("engines: %+v", v.Engines)
	}

	// A running engine's drive can't be erased.
	m := a.engines
	m.mu.Lock()
	e, _ := m.getLocked("big")
	e.status, e.modelPath = "ready", filepath.Join(root, "Volumes", "T7", "x.gguf")
	m.mu.Unlock()
	v = a.drives.List(context.Background(), true)
	if d, _ := findDrive(v.Drives, "disk8"); d.CanStripe || !strings.Contains(d.Why, "Big Model is reading its model from it") {
		t.Fatalf("the drive a running engine reads: %+v", d)
	}
}

func TestADrivesKeyChangesWithWhatsOnIt(t *testing.T) {
	root := t.TempDir()
	a, _ := testDriveApp(t, root)
	f := studioDisks(root, a.dataDir)
	f.install(t)
	before, _ := findDrive(a.drives.List(context.Background(), true).Drives, "disk11")
	f.mu.Lock()
	f.disk("disk11").Partitions[1].DiskUUID = "E2-other" // another drive at the same disk number
	f.mu.Unlock()
	after, _ := findDrive(a.drives.List(context.Background(), true).Drives, "disk11")
	if before.Key == "" || before.Key == after.Key {
		t.Fatalf("keys %q and %q", before.Key, after.Key)
	}
}

func TestMakingAStripeChecksEveryDriveFirst(t *testing.T) {
	root := t.TempDir()
	a, pieces := testDriveApp(t, root)
	f := studioDisks(root, a.dataDir)
	f.install(t)
	d := a.drives
	ctx := context.Background()
	v := d.List(ctx, true)
	key := func(id string) string { dv, _ := findAnyDrive(v, id); return dv.Key }

	// An engine's copy on the camera drive: forgotten once that drive is erased.
	camera := filepath.Join(root, "Volumes", "CAMERA", "Big-Model", "Q8_0", filepath.Base(pieces[0]))
	if err := a.engines.AddCopy("big", camera); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		name  string
		picks []drivePick
		want  string
	}{
		{"", []drivePick{{"disk10", key("disk10")}, {"disk11", key("disk11")}}, "give the stripe a name"},
		{"../Evil", []drivePick{{"disk10", key("disk10")}, {"disk11", key("disk11")}}, "give the stripe a name"},
		{strings.Repeat("x", 31), []drivePick{{"disk10", key("disk10")}, {"disk11", key("disk11")}}, "give the stripe a name"},
		{"Fast", []drivePick{{"disk10", key("disk10")}}, "two drives or more"},
		{"Fast", []drivePick{{"disk10", key("disk10")}, {"disk4", key("disk4")}}, "it's in the stripe EnvoyStripe"},
		{"Fast", []drivePick{{"disk10", key("disk10")}, {"disk12", key("disk12")}}, "Chimera's own files are on it"},
		{"Fast", []drivePick{{"disk10", key("disk10")}, {"disk11", "0123456789abcdef"}}, "isn't the one you picked"},
		{"Fast", []drivePick{{"disk10", key("disk10")}, {"disk10", key("disk10")}}, "picked twice"},
		{"Fast", []drivePick{{"disk10", key("disk10")}, {"disk99", "x"}}, "isn't plugged in any more"},
		{"envoystripe", []drivePick{{"disk10", key("disk10")}, {"disk11", key("disk11")}}, "already a stripe called"},
	} {
		if _, err := d.MakeStripe(ctx, c.name, c.picks); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%q %v: got %v, want %q", c.name, c.picks, err, c.want)
		}
	}
	if n := len(f.commands()); n != 0 {
		t.Fatalf("a refused stripe ran %d commands", n)
	}

	// The real one: diskutil makes it, and the stripe appears with its volume.
	f.do = func(args []string) error {
		if args[0] != "appleRAID" {
			return nil
		}
		f.drop("disk10", "disk11")
		for _, id := range []string{"disk10", "disk11"} {
			f.all.AllDisksAndPartitions = append(f.all.AllDisksAndPartitions, duDisk{DeviceIdentifier: id, Size: tb2TB, Content: "GUID_partition_scheme",
				Partitions: []duPart{{DeviceIdentifier: id + "s2", Content: "Apple_RAID", DiskUUID: id + "-new", Size: 2000054960128}}})
		}
		mount := filepath.Join(root, "Volumes", "Fast")
		_ = os.MkdirAll(mount, 0o755)
		f.all.AllDisksAndPartitions = append(f.all.AllDisksAndPartitions,
			duDisk{DeviceIdentifier: "disk14", Size: 4000109887488, Content: "Apple_APFS"},
			duDisk{DeviceIdentifier: "disk15", Size: 4000109887488, Content: "Apple_APFS_Container", APFSPhysicalStores: []duStore{{DeviceIdentifier: "disk14"}},
				APFSVolumes: []duVol{{DeviceIdentifier: "disk15s1", VolumeName: "Fast", MountPoint: mount, CapacityInUse: 1 << 20}}})
		set := duRAID{Name: "Fast", UUID: "FA57", BSD: "disk14", Status: "Online", Level: "Stripe", Size: 4000109887488}
		set.Members = append(set.Members, f.raid.Sets[0].Members[0], f.raid.Sets[0].Members[0])
		set.Members[0].BSD, set.Members[1].BSD = "disk10s2", "disk11s2"
		f.raid.Sets = append(f.raid.Sets, set)
		return nil
	}
	j, err := d.MakeStripe(ctx, "Fast", []drivePick{{"disk10", key("disk10")}, {"disk11", key("disk11")}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.MakeStripe(ctx, "Other", []drivePick{{"disk10", key("disk10")}, {"disk11", key("disk11")}}); err == nil {
		t.Fatal("a second job started while the first ran")
	}
	done := waitJob(t, d, j.ID)
	if done.State != "done" || !strings.Contains(done.Result, "Fast is ready: 4.0 TB from 2 drives") || done.Volume != filepath.Join(root, "Volumes", "Fast") {
		t.Fatalf("job: %+v", done)
	}
	if got := f.commands(); len(got) != 1 || strings.Join(got[0], " ") != "appleRAID create stripe Fast APFS disk10 disk11" {
		t.Fatalf("commands: %q", got)
	}
	if em := a.engines.Models()[0]; em.Copies[camera] {
		t.Fatal("the copy on the erased camera drive is still remembered")
	}

	// diskutil's own refusal comes back as it is.
	f.do = func(args []string) error { return errors.New("Error: -69877: Couldn't open device") }
	v = d.List(ctx, true)
	j, err = d.MakeStripe(ctx, "Faster", []drivePick{{"disk8", key("disk8")}, {"disk10", func() string { dv, _ := findAnyDrive(v, "disk10"); return dv.Key }()}})
	if err == nil {
		t.Fatal("disk10 is in Fast now: refused")
	}
	if !strings.Contains(err.Error(), "it's in the stripe Fast") {
		t.Fatal(err)
	}
}

func TestModelFilesAndWhereACopyGoes(t *testing.T) {
	dir := t.TempDir()
	pieces := makeModel(t, filepath.Join(dir, "models", "M", "Q4"), "m", 10, 20, 30)
	files, total, err := modelFiles(pieces[1])
	if err != nil || len(files) != 3 || total != 60 || files[0] != pieces[0] {
		t.Fatalf("split GGUF: %v %d %v", files, total, err)
	}
	os.Remove(pieces[2])
	if _, _, err := modelFiles(pieces[0]); err == nil || !strings.Contains(err.Error(), "piece 3 of 3") {
		t.Fatalf("a missing piece: %v", err)
	}
	folder := filepath.Join(dir, "mlx-model")
	_ = os.MkdirAll(filepath.Join(folder, "sub"), 0o755)
	_ = os.MkdirAll(filepath.Join(folder, ".git"), 0o755)
	for _, p := range []string{"config.json", "model-00001-of-00002.safetensors", "sub/tok.json", ".DS_Store", ".git/HEAD"} {
		_ = os.WriteFile(filepath.Join(folder, p), []byte(p), 0o644)
	}
	files, total, err = modelFiles(folder)
	if err != nil || len(files) != 3 || total != int64(len("config.json")+len("model-00001-of-00002.safetensors")+len("sub/tok.json")) {
		t.Fatalf("a folder: %v %d %v", files, total, err)
	}
	for _, c := range []struct {
		path string
		dir  bool
		want string
	}{
		{"/Users/alex/models/DeepSeek-V4.1-Flash-1017/Q8_0/DeepSeek-V4.1-Flash-1017-Q8_0-00001-of-00010.gguf", false, "DeepSeek-V4.1-Flash-1017/Q8_0/DeepSeek-V4.1-Flash-1017-Q8_0-00001-of-00010.gguf"},
		{"/Volumes/EnvoyStripe/DeepSeek-V4.1-Flash-1017/Q8_0/x.gguf", false, "DeepSeek-V4.1-Flash-1017/Q8_0/x.gguf"},
		{"/Users/alex/Downloads/llama/x.gguf", false, "llama/x.gguf"},
		{"/Users/alex/Models/mlx-model", true, "mlx-model"},
		{"/Users/alex/Downloads/mlx-model", true, "mlx-model"},
	} {
		if got := modelRel(c.path, c.dir); got != c.want {
			t.Errorf("modelRel(%s) = %s, want %s", c.path, got, c.want)
		}
	}
	items := copyItems(folder, "/Volumes/X/mlx-model", files, true)
	if items[2].Dst != "/Volumes/X/mlx-model/sub/tok.json" {
		t.Fatalf("a folder's file goes to %s", items[2].Dst)
	}
}

func TestACopyIsReadBackAndFixed(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("F_NOCACHE is the Mac's")
	}
	dir := t.TempDir()
	pieces := makeModel(t, filepath.Join(dir, "src"), "m", 130<<20+17, 3<<20, 1)
	dst := filepath.Join(dir, "dst", "Model")
	items := func() []*copyItem {
		files, _, _ := modelFiles(pieces[0])
		return copyItems(pieces[0], filepath.Join(dst, filepath.Base(pieces[0])), files, false)
	}
	t.Cleanup(func() { copyHook = nil })
	flip := func(path string, at int64) {
		f, err := os.OpenFile(path, os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		b := make([]byte, 1)
		f.ReadAt(b, at)
		b[0] ^= 0x5a
		f.WriteAt(b, at)
		f.Close()
	}
	var phases []string
	var mu sync.Mutex
	progress := func(phase string, done, total int64) {
		mu.Lock()
		if len(phases) == 0 || phases[len(phases)-1] != phase {
			phases = append(phases, phase)
		}
		mu.Unlock()
	}

	// One chunk comes back wrong once it's written: the check finds it and copies it again.
	copyHook = func(phase string, it *copyItem) {
		if phase == "copied" && strings.HasSuffix(it.Src, "00001-of-00003.gguf") {
			flip(it.part, 100<<20) // in its second chunk
		}
	}
	n, err := copyChecked(context.Background(), items(), progress)
	if err != nil || n != 1 {
		t.Fatalf("recopied %d, %v", n, err)
	}
	for _, p := range pieces {
		mustSameBytes(t, p, filepath.Join(dst, filepath.Base(p)))
	}
	if !slices.Equal(phases, []string{"copy", "check"}) {
		t.Fatalf("phases %v", phases)
	}
	if left, _ := filepath.Glob(filepath.Join(dst, ".*chimera-part")); len(left) != 0 {
		t.Fatalf("part files left: %v", left)
	}

	// Copied already and the same: read and compared, nothing written.
	st, _ := os.Stat(filepath.Join(dst, filepath.Base(pieces[1])))
	phases, copyHook = nil, nil
	time.Sleep(20 * time.Millisecond)
	if n, err := copyChecked(context.Background(), items(), progress); err != nil || n != 0 {
		t.Fatalf("again: %d %v", n, err)
	}
	if st2, _ := os.Stat(filepath.Join(dst, filepath.Base(pieces[1]))); !st2.ModTime().Equal(st.ModTime()) {
		t.Fatal("a file that was already there and right was written again")
	}
	if !slices.Equal(phases, []string{"read", "check"}) {
		t.Fatalf("phases %v", phases)
	}

	// Another file of one of their names is never replaced, nor are the others put beside it: one that differs in a
	// byte, one of another size, and one that comes while the model is copied.
	theirs := filepath.Join(dst, filepath.Base(pieces[1]))
	refused := func(holds []byte) {
		t.Helper()
		if _, err := copyChecked(context.Background(), items(), progress); err == nil || err.Error() != "Another file called m-00002-of-00003.gguf is in "+dst+". Move it away, then copy again." {
			t.Fatalf("beside another file: %v", err)
		}
		if b, _ := os.ReadFile(theirs); !bytes.Equal(b, holds) {
			t.Fatal("the other file was changed")
		}
		if got := inFolder(t, dst); !slices.Equal(got, []string{"m-00002-of-00003.gguf"}) {
			t.Fatalf("there now: %q", got)
		}
	}
	flip(theirs, 5)
	if err := errors.Join(os.Remove(filepath.Join(dst, filepath.Base(pieces[0]))), os.Remove(filepath.Join(dst, filepath.Base(pieces[2])))); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(theirs)
	refused(b)
	if err := os.WriteFile(theirs, []byte("theirs"), 0o644); err != nil {
		t.Fatal(err)
	}
	phases = nil
	refused([]byte("theirs"))
	if phases != nil {
		t.Fatalf("a file's size says it before anything is copied: %v", phases)
	}
	if err := os.Remove(theirs); err != nil {
		t.Fatal(err)
	}
	copyHook = func(phase string, it *copyItem) { _ = os.WriteFile(theirs, []byte("theirs too"), 0o644) }
	refused([]byte("theirs too"))

	// A drive that keeps giving back the wrong bytes: the copy fails, and leaves nothing.
	os.RemoveAll(dst)
	copyHook = func(phase string, it *copyItem) {
		if strings.HasSuffix(it.Src, "00002-of-00003.gguf") {
			flip(it.part, 7)
		}
	}
	if _, err := copyChecked(context.Background(), items(), progress); err == nil || !strings.Contains(err.Error(), "the drive may be failing") {
		t.Fatalf("got %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(dst, "*")); len(left) != 0 {
		t.Fatalf("left after a failed copy: %v", left)
	}
	if left, _ := filepath.Glob(filepath.Join(dst, ".*")); len(left) != 0 {
		t.Fatalf("part files left after a failed copy: %v", left)
	}

	// Stopped halfway: nothing left either.
	copyHook = nil
	ctx, cancel := context.WithCancel(context.Background())
	copyHook = func(phase string, it *copyItem) { cancel() }
	if _, err := copyChecked(ctx, items(), progress); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(dst, "*")); len(left) != 0 {
		t.Fatalf("left after a stop: %v", left)
	}
	if left, _ := filepath.Glob(filepath.Join(dst, ".*")); len(left) != 0 {
		t.Fatalf("part files left after a stop: %v", left)
	}
}

func TestCopyingAModelMakesTheEngineLoadIt(t *testing.T) {
	root := t.TempDir()
	a, pieces := testDriveApp(t, root)
	f := studioDisks(root, a.dataDir)
	f.install(t)
	d := a.drives
	ctx := context.Background()
	if _, err := d.CopyModel(ctx, "nope", filepath.Join(root, "Volumes", "T7")); err == nil {
		t.Fatal("an engine that isn't there")
	}
	if _, err := d.CopyModel(ctx, "big", filepath.Join(root, "Volumes", "Elsewhere")); err == nil {
		t.Fatal("a volume that isn't there")
	}
	// The window's Context slider set, then a copy: both kept in engine-settings.json.
	if _, err := a.engines.SetContext("big", 65536); err != nil {
		t.Fatal(err)
	}
	t7 := filepath.Join(root, "Volumes", "T7")
	j, err := d.CopyModel(ctx, "big", t7)
	if err != nil {
		t.Fatal(err)
	}
	done := waitJob(t, d, j.ID)
	if done.State != "done" || !strings.Contains(done.Result, "Big Model now loads its model from T7") || done.Total != 5<<20+1+130<<20+17+4097 || done.Phase != "check" {
		t.Fatalf("job: %+v", done)
	}
	want := filepath.Join(t7, "Big-Model", "Q8_0", filepath.Base(pieces[0]))
	for _, p := range pieces {
		mustSameBytes(t, p, filepath.Join(filepath.Dir(want), filepath.Base(p)))
	}
	if p := a.engines.Models()[0].Loads; p != want {
		t.Fatalf("loads %s, want %s", p, want)
	}
	b, _ := os.ReadFile(filepath.Join(a.dataDir, "engine-settings.json"))
	var sets map[string]engineSetting
	if json.Unmarshal(b, &sets) != nil || sets["big"].Context != 65536 || !slices.Equal(sets["big"].Copies, []string{want}) {
		t.Fatalf("engine-settings.json: %s", b)
	}
	b0, _ := os.ReadFile(filepath.Join(a.dataDir, "engines.json"))
	if strings.Contains(string(b0), "T7") {
		t.Fatal("engines.json was changed")
	}
	// The slider back to engines.json's window keeps the copy.
	if _, err := a.engines.SetContext("big", 32768); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(filepath.Join(a.dataDir, "engine-settings.json"))
	if json.Unmarshal(b, &sets) != nil || sets["big"].Context != 0 || len(sets["big"].Copies) != 1 {
		t.Fatalf("engine-settings.json after the slider: %s", b)
	}
	// The listing says so: the copy is on T7 and it's the one loaded; the internal one stays.
	v := d.List(ctx, true)
	t7d, _ := findDrive(v.Drives, "disk8")
	if ms := t7d.Volumes[0].Models; len(ms) != 1 || !ms[0].Loads || !ms[0].Copied {
		t.Fatalf("T7's models: %+v", ms)
	}
	if ms := v.Internal.Volumes[0].Models; len(ms) != 1 || ms[0].Loads {
		t.Fatalf("the internal drive's: %+v", ms)
	}
	// Copying to where it loads from already is refused.
	if _, err := d.CopyModel(ctx, "big", t7); err == nil || !strings.Contains(err.Error(), "already loads its model from T7") {
		t.Fatalf("got %v", err)
	}
	// Its drive unplugged (the copy gone): the engine loads from the internal drive again.
	os.RemoveAll(filepath.Join(t7, "Big-Model"))
	if p := a.engines.Models()[0].Loads; p != pieces[0] {
		t.Fatalf("loads %s with the copy gone", p)
	}
	// Erasing T7's drive forgets the copy.
	a.engines.DropCopiesUnder([]string{t7})
	b, _ = os.ReadFile(filepath.Join(a.dataDir, "engine-settings.json"))
	if strings.Contains(string(b), "T7") {
		t.Fatalf("still remembered: %s", b)
	}
}

// A copy meets another file of the name: that one is left alone and named, and the engine loads its model from where it did.
func TestACopyLeavesAnotherFileAlone(t *testing.T) {
	root := t.TempDir()
	a, pieces := testDriveApp(t, root)
	studioDisks(root, a.dataDir).install(t)
	t7 := filepath.Join(root, "Volumes", "T7")
	folder := filepath.Join(t7, "Big-Model", "Q8_0")
	theirs := filepath.Join(folder, filepath.Base(pieces[2]))
	if err := errors.Join(os.MkdirAll(folder, 0o755), os.WriteFile(theirs, []byte("another build"), 0o644)); err != nil {
		t.Fatal(err)
	}
	j, err := a.drives.CopyModel(context.Background(), "big", t7)
	if err != nil {
		t.Fatal(err)
	}
	if done := waitJob(t, a.drives, j.ID); done.State != "failed" || done.Error != "Another file called big-00003-of-00003.gguf is in "+folder+". Move it away, then copy again." {
		t.Errorf("%+v", done)
	}
	if b, _ := os.ReadFile(theirs); string(b) != "another build" || !slices.Equal(inFolder(t, folder), []string{filepath.Base(theirs)}) {
		t.Errorf("it holds %q now, beside %q", b, inFolder(t, folder))
	}
	if m := a.engines.Models()[0]; m.Loads != pieces[0] || len(m.Copies) != 0 {
		t.Errorf("its engine: %+v", m)
	}
}

func TestEjectingMountingAndTakingApartAStripe(t *testing.T) {
	root := t.TempDir()
	a, _ := testDriveApp(t, root)
	f := studioDisks(root, a.dataDir)
	f.install(t)
	d := a.drives
	ctx := context.Background()
	v := d.List(ctx, true)
	es := v.Stripes[0]

	// An engine reading from the stripe: asked first, stopped only when told to.
	m := a.engines
	m.mu.Lock()
	e, _ := m.getLocked("big")
	e.status, e.modelPath = "ready", filepath.Join(root, "Volumes", "EnvoyStripe", "Big-Model", "x.gguf")
	m.mu.Unlock()
	_, err := d.Eject(ctx, es.UUID, "", es.Key, false)
	var reading errEnginesReading
	if !errors.As(err, &reading) || !slices.Equal(reading.names, []string{"Big Model"}) {
		t.Fatalf("got %v", err)
	}
	if _, err := d.Eject(ctx, es.UUID, "", "stale-key", true); err == nil || !strings.Contains(err.Error(), "changed since you looked") {
		t.Fatalf("a stale key: %v", err)
	}
	j, err := d.Eject(ctx, es.UUID, "", es.Key, true)
	if err != nil {
		t.Fatal(err)
	}
	done := waitJob(t, d, j.ID)
	if done.State != "done" || !strings.Contains(done.Result, "EnvoyStripe is ejected: you can unplug its 2 drives now") {
		t.Fatalf("job: %+v", done)
	}
	if a.engines.Running("big") {
		t.Fatal("the engine is still running")
	}
	if got := f.commands(); len(got) != 3 || strings.Join(got[0], " ") != "eject disk6" || strings.Join(got[1], " ") != "eject disk5" || strings.Join(got[2], " ") != "eject disk4" {
		t.Fatalf("commands: %q", got)
	}

	// Online with its volume unmounted (plugged in again): Mount mounts it.
	f.mu.Lock()
	f.disk("disk7").APFSVolumes[0].MountPoint = ""
	f.did = nil
	f.mu.Unlock()
	j, err = d.Mount(ctx, es.UUID)
	if err != nil {
		t.Fatal(err)
	}
	if done := waitJob(t, d, j.ID); done.State != "done" || strings.Join(f.commands()[0], " ") != "mountDisk disk6" {
		t.Fatalf("mount: %+v %q", done, f.commands())
	}
	if _, err := d.Mount(ctx, v.Stripes[1].UUID); err == nil || !strings.Contains(err.Error(), "plug in all its drives") {
		t.Fatalf("mounting an offline stripe: %v", err)
	}

	// Taken apart: deleted, then each drive erased on its own.
	if _, err := d.Split(ctx, v.Stripes[1].UUID, v.Stripes[1].Key, true); err == nil || !strings.Contains(err.Error(), "isn't whole") {
		t.Fatalf("taking apart an offline stripe: %v", err)
	}
	f.mu.Lock()
	f.did = nil
	f.do = func(args []string) error {
		if strings.Join(args[:2], " ") == "appleRAID delete" {
			f.raid.Sets = f.raid.Sets[1:]
			f.drop("disk6", "disk7")
			f.disk("disk4").Partitions[1].Content = "Apple_RAID_Offline"
			f.disk("disk5").Partitions[1].Content = "Apple_RAID_Offline"
		}
		return nil
	}
	f.disk("disk7").APFSVolumes[0].VolumeName = "Nowhere At All" // its volume isn't mounted now
	f.mu.Unlock()
	if err := m.AddCopy("big", "/Volumes/Nowhere At All/big.gguf"); err != nil {
		t.Fatal(err)
	}
	v = d.List(ctx, true)
	j, err = d.Split(ctx, es.UUID, v.Stripes[0].Key, true)
	if err != nil {
		t.Fatal(err)
	}
	done = waitJob(t, d, j.ID)
	if done.State != "done" || !strings.Contains(done.Result, "its drives are now EnvoyStripe 1 and EnvoyStripe 2") {
		t.Fatalf("split: %+v", done)
	}
	var got []string
	for _, c := range f.commands() {
		got = append(got, strings.Join(c, " "))
	}
	if want := []string{"appleRAID delete ACCA63FF-8276-4620-96A1-4E07D0A1CB71", "eraseDisk APFS EnvoyStripe 1 GPT disk5", "eraseDisk APFS EnvoyStripe 2 GPT disk4"}; !slices.Equal(got, want) {
		t.Fatalf("commands %q, want %q", got, want)
	}
	if left := m.Models()[0].Copies; len(left) != 0 {
		t.Fatalf("the engine's copy on it is still known: %v", left)
	}
}

// What was on a volume that isn't mounted is known by where it is when it is: not when another drive of its name is there now.
func TestWhereAnErasedDrivesVolumesWere(t *testing.T) {
	was := bigMounted
	t.Cleanup(func() { bigMounted = was })
	bigMounted = func(mount string) bool { return mount == "/Volumes/T7" }
	got := volumeMounts([]DriveView{{Volumes: []VolumeView{{Name: "T7"}, {Name: "Old"}, {}}}, {Volumes: []VolumeView{{Name: "T7", Mount: "/Volumes/T7 1"}}}})
	if want := []string{"/Volumes/Old", "/Volumes/T7 1"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestTestingADrivesSpeed(t *testing.T) {
	root := t.TempDir()
	a, _ := testDriveApp(t, root)
	f := studioDisks(root, a.dataDir)
	f.install(t)
	d := a.drives
	camera := filepath.Join(root, "Volumes", "CAMERA")
	j, err := d.TestSpeed(context.Background(), camera)
	if err != nil {
		t.Fatal(err)
	}
	done := waitJob(t, d, j.ID)
	if done.State != "done" || !strings.Contains(done.Result, "CAMERA reads ") || !strings.Contains(done.Result, "and writes ") {
		t.Fatalf("job: %+v", done)
	}
	if fileExists(filepath.Join(camera, ".chimera-speed-test")) {
		t.Fatal("the test file was left")
	}
	v := d.List(context.Background(), true)
	cd, _ := findDrive(v.Drives, "disk11")
	if r := cd.Volumes[0].Speed; r == nil || r.Read <= 0 || r.Write <= 0 || !strings.Contains(r.How, "test file") {
		t.Fatalf("the result kept: %+v", r)
	}
	if b, err := os.ReadFile(filepath.Join(a.dataDir, "drive-tests.json")); err != nil || !strings.Contains(string(b), "CAMERA|") {
		t.Fatalf("drive-tests.json: %s %v", b, err)
	}
	if _, err := d.TestSpeed(context.Background(), filepath.Join(root, "Volumes", "Elsewhere")); err == nil {
		t.Fatal("a volume that isn't there")
	}
}

// TestRealStripeOnDiskImages makes a real AppleRAID stripe of two blank 1 GB
// disk images, copies an engine's model onto it, tests it, ejects it, plugs it
// back in (attaches the images again), mounts it and takes it apart, all through
// diskutil as the Models page does. No real drive is touched: only disk images
// in the test's own folder count as drives (CHIMERA_TEST_DRIVE_IMAGES), each is
// checked to be one before anything runs, and every drive the test picks is
// one of them. It changes disks, so it runs only when asked: CHIMERA_TEST_RAID=1.
func TestRealStripeOnDiskImages(t *testing.T) {
	if runtime.GOOS != "darwin" || os.Getenv("CHIMERA_TEST_RAID") != "1" {
		t.Skip("set CHIMERA_TEST_RAID=1 on a Mac to make, copy onto, eject and take apart a real stripe of two disk images")
	}
	root := t.TempDir()
	imgs := filepath.Join(root, "images")
	_ = os.MkdirAll(imgs, 0o755)
	t.Setenv("CHIMERA_TEST_DRIVE_IMAGES", imgs)
	ctx := context.Background()
	run := func(name string, args ...string) []byte {
		t.Helper()
		out, err := exec.Command(name, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v\n%s", name, args, err, out)
		}
		return out
	}
	ours := map[string]bool{}
	attach := func(file string) string {
		t.Helper()
		out := run("hdiutil", "attach", "-imagekey", "diskimage-class=CRawDiskImage", "-nomount", "-plist", file)
		cmd := exec.Command("plutil", "-convert", "json", "-o", "-", "-")
		cmd.Stdin = bytes.NewReader(out)
		js, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		var att struct {
			Entities []struct {
				Dev string `json:"dev-entry"`
			} `json:"system-entities"`
		}
		id := ""
		_ = json.Unmarshal(js, &att)
		for _, e := range att.Entities { // the whole disk, not a partition on it
			if d := strings.TrimPrefix(e.Dev, "/dev/"); wholeOf(d) == d {
				id = d
			}
		}
		if id == "" {
			t.Fatalf("hdiutil attach: %s", js)
		}
		var in duInfo
		if err := driveList(ctx, &in, "info", "-plist", id); err != nil || in.BusProtocol != "Disk Image" || in.Size != 1<<30 {
			t.Fatalf("%s isn't the 1 GB test image (%+v, %v): stopping", id, in, err)
		}
		ours[id] = true
		return id
	}
	detachAll := func() {
		b, err := driveJSON(ctx, "hdiutil", "info", "-plist")
		if err != nil {
			return
		}
		var info struct {
			Images []struct {
				Path     string `json:"image-path"`
				Entities []struct {
					Dev string `json:"dev-entry"`
				} `json:"system-entities"`
			} `json:"images"`
		}
		_ = json.Unmarshal(b, &info)
		for _, im := range info.Images {
			if strings.HasPrefix(im.Path, imgs+"/") && len(im.Entities) > 0 {
				_ = exec.Command("hdiutil", "detach", "-force", im.Entities[0].Dev).Run()
			}
		}
	}
	name := fmt.Sprintf("ChimeraT%d", os.Getpid()%100000)
	t.Cleanup(detachAll)
	for _, img := range []string{"a.img", "b.img"} {
		run("mkfile", "-n", "1g", filepath.Join(imgs, img))
	}
	ida, idb := attach(filepath.Join(imgs, "a.img")), attach(filepath.Join(imgs, "b.img"))
	t.Cleanup(func() { // a stripe left by a failed run: only if it's made of our images
		var raid duRAIDList
		_ = driveList(ctx, &raid, "appleRAID", "list", "-plist")
		imgsNow := testImages(ctx)
		for _, s := range raid.Sets {
			mine := s.Name == name && len(s.Members) > 0
			for _, m := range s.Members {
				mine = mine && m.BSD != "" && imgsNow[wholeOf(m.BSD)]
			}
			if mine {
				_ = exec.Command("diskutil", "appleRAID", "delete", s.UUID).Run()
			}
		}
	})

	a, pieces := testDriveApp(t, root)
	d := a.drives
	v := d.List(ctx, true)
	var picks []drivePick
	for _, dv := range v.Drives {
		if ours[dv.ID] {
			if !dv.CanStripe || dv.Link.Kind != "Disk Image" {
				t.Fatalf("test image %+v", dv)
			}
			picks = append(picks, drivePick{dv.ID, dv.Key})
		}
	}
	if len(picks) != 2 || !ours[picks[0].ID] || !ours[picks[1].ID] || picks[0].ID == picks[1].ID {
		t.Fatalf("picked %v of %s and %s", picks, ida, idb)
	}

	// Make it.
	j, err := d.MakeStripe(ctx, name, picks)
	if err != nil {
		t.Fatal(err)
	}
	done := waitJob(t, d, j.ID)
	mount := "/Volumes/" + name
	if done.State != "done" || done.Volume != mount {
		t.Fatalf("make: %+v", done)
	}
	v = d.List(ctx, true)
	var s *StripeView
	for i := range v.Stripes {
		if v.Stripes[i].Name == name {
			s = &v.Stripes[i]
		}
	}
	if s == nil || s.Status != "Online" || len(s.Members) != 2 || len(s.Volumes) != 1 || s.Volumes[0].Mount != mount {
		t.Fatalf("the new stripe: %+v", s)
	}

	// Copy the engine's model onto it: it then loads from there.
	j, err = d.CopyModel(ctx, "big", mount)
	if err != nil {
		t.Fatal(err)
	}
	if done := waitJob(t, d, j.ID); done.State != "done" {
		t.Fatalf("copy: %+v", done)
	}
	want := filepath.Join(mount, "Big-Model", "Q8_0", filepath.Base(pieces[0]))
	if p := a.engines.Models()[0].Loads; p != want {
		t.Fatalf("loads %s", p)
	}
	for _, p := range pieces {
		mustSameBytes(t, p, filepath.Join(filepath.Dir(want), filepath.Base(p)))
	}

	// Test its speed (no file of 1 GB on it: a test file).
	j, err = d.TestSpeed(ctx, mount)
	if err != nil {
		t.Fatal(err)
	}
	if done := waitJob(t, d, j.ID); done.State != "done" || !strings.Contains(done.Result, " reads ") {
		t.Fatalf("test: %+v", done)
	}
	t.Logf("speed: %s", d.Job().Result)

	// Eject it, plug it back in, mount it.
	v = d.List(ctx, true)
	for i := range v.Stripes {
		if v.Stripes[i].Name == name {
			s = &v.Stripes[i]
		}
	}
	j, err = d.Eject(ctx, s.UUID, "", s.Key, false)
	if err != nil {
		t.Fatal(err)
	}
	if done := waitJob(t, d, j.ID); done.State != "done" {
		t.Fatalf("eject: %+v", done)
	}
	if fileExists(want) {
		t.Fatal("still mounted after the eject")
	}
	if p := a.engines.Models()[0].Loads; p != pieces[0] {
		t.Fatalf("with the stripe unplugged it loads %s", p)
	}
	ours = map[string]bool{}
	attach(filepath.Join(imgs, "a.img"))
	attach(filepath.Join(imgs, "b.img"))
	var back *StripeView
	for range 40 {
		v = d.List(ctx, true)
		for i := range v.Stripes {
			if v.Stripes[i].Name == name && v.Stripes[i].Status == "Online" {
				back = &v.Stripes[i]
			}
		}
		if back != nil {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if back == nil {
		t.Fatalf("the stripe didn't come back: %+v", v.Stripes)
	}
	if !fileExists(want) {
		j, err = d.Mount(ctx, back.UUID)
		if err != nil {
			t.Fatal(err)
		}
		if done := waitJob(t, d, j.ID); done.State != "done" {
			t.Fatalf("mount: %+v", done)
		}
	}
	if p := a.engines.Models()[0].Loads; p != want {
		t.Fatalf("back again it loads %s", p)
	}
	mustSameBytes(t, pieces[1], filepath.Join(filepath.Dir(want), filepath.Base(pieces[1])))

	// Take it apart: two empty drives of its name.
	v = d.List(ctx, true)
	for i := range v.Stripes {
		if v.Stripes[i].Name == name {
			back = &v.Stripes[i]
		}
	}
	for _, m := range back.Members {
		if !ours[m.ID] {
			t.Fatalf("%s isn't one of the test's images: stopping", m.ID)
		}
	}
	j, err = d.Split(ctx, back.UUID, back.Key, false)
	if err != nil {
		t.Fatal(err)
	}
	if done := waitJob(t, d, j.ID); done.State != "done" || !strings.Contains(done.Result, name+" 1 and "+name+" 2") {
		t.Fatalf("split: %+v", done)
	}
	for _, n := range []string{name + " 1", name + " 2"} {
		if !fileExists("/Volumes/" + n) {
			t.Fatalf("/Volumes/%s isn't there", n)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(a.dataDir, "engine-settings.json")); strings.Contains(string(b), name) {
		t.Fatalf("the erased stripe's copy is still remembered: %s", b)
	}
}

// A listing that's held up (macOS waiting for the person to let Chimera read a
// drive) holds up neither the window nor the panel, which gets the last listing
// with a note; what changes drives waits for a listing begun after it asked.
func TestTheDrivesListGoesOnWhileAListingIsHeldUp(t *testing.T) {
	root := t.TempDir()
	a, _ := testDriveApp(t, root)
	f := studioDisks(root, a.dataDir)
	f.install(t)
	old := listWait
	listWait = 200 * time.Millisecond
	t.Cleanup(func() { listWait = old })
	var mu sync.Mutex
	var hold chan struct{}
	holdUp := func() { mu.Lock(); hold = make(chan struct{}); mu.Unlock() }
	letGo := func() {
		mu.Lock()
		if hold != nil {
			close(hold)
			hold = nil
		}
		mu.Unlock()
	}
	inner := driveJSON
	driveJSON = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if name == "diskutil" && strings.Join(args, " ") == "list -plist" {
			mu.Lock()
			h := hold
			mu.Unlock()
			if h != nil {
				<-h
			}
		}
		return inner(ctx, name, args...)
	}
	d := a.drives
	t.Cleanup(func() { // no listing left running on the real diskutil once the fake is gone
		letGo()
		for range 100 {
			d.mu.Lock()
			busy := d.building != nil
			d.mu.Unlock()
			if !busy {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	})

	holdUp()
	start := time.Now()
	v := d.List(context.Background(), false)
	if took := time.Since(start); took > 2*time.Second || !strings.Contains(v.Waiting, "click Allow") || len(v.Stripes) != 0 || !v.Supported {
		t.Fatalf("held up at first (%s): %+v", took, v)
	}
	d.Job() // the state's part: never waits on a listing
	got := make(chan DrivesView, 1)
	go func() { v, _ := d.listNow(); got <- v }()
	select {
	case <-got:
		t.Fatal("what changes drives didn't wait for a listing")
	case <-time.After(400 * time.Millisecond):
	}
	letGo()
	select {
	case v := <-got:
		if len(v.Stripes) != 2 || v.Waiting != "" {
			t.Fatalf("listNow: %+v", v)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("listNow didn't finish")
	}
	if v := d.List(context.Background(), false); v.Waiting != "" || len(v.Stripes) != 2 {
		t.Fatalf("after: %+v", v)
	}

	// Held up again: the last listing, with the note.
	d.forget()
	holdUp()
	if v := d.List(context.Background(), false); !strings.Contains(v.Waiting, "click Allow") || len(v.Stripes) != 2 {
		t.Fatalf("held up again: %+v", v)
	}
	letGo()
	if v, err := d.listNow(); err != nil || len(v.Stripes) != 2 {
		t.Fatalf("let go again: %v %+v", err, v)
	}
}
