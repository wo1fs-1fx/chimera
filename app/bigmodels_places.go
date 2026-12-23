package main

// Where a big model can go (bigmodels.go): this computer's own drive, or on a Mac another one that's plugged in,
// and whether there's room on it for this one and all that's on its way there already.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	bigSpare = int64(20e9) // stays free on the computer's own drive, for everything else
	bigLeast = int64(3e9)  // with less than this free there a download stops, whatever took the room
	fat4GB   = int64(4<<30) - 1
)

// bigPlace is a drive a model can go to.
type bigPlace struct {
	To   string  `json:"to"` // where it's mounted ("": this computer's own drive)
	Name string  `json:"name"`
	Free int64   `json:"free"`           // bytes
	Read float64 `json:"read,omitempty"` // bytes a second, as it was measured
	Link string  `json:"link,omitempty"` // how it's plugged in, where it wasn't
	Why  string  `json:"why,omitempty"`  // why the model can't go there
	Last bool    `json:"last,omitempty"` // the last one went there
}

// bigDrives are the drives plugged in, besides this computer's own (a variable, for tests).
var bigDrives = func(ctx context.Context, d *DriveManager) []bigPlace {
	if !drivesSupported() {
		return nil
	}
	v := d.List(ctx, true)
	var out []bigPlace
	add := func(name string, vv VolumeView, link string) {
		if vv.Mount == "" || vv.Mount == "/" {
			return
		}
		p := bigPlace{To: vv.Mount, Name: firstOf(vv.Name, name), Free: vv.Free, Link: link}
		if vv.Speed != nil {
			p.Read = vv.Speed.Read
		}
		out = append(out, p)
	}
	for _, s := range v.Stripes {
		for _, vv := range s.Volumes {
			add(s.Name, vv, "a stripe of "+countOf(len(s.Members), "drive", "drives"))
		}
	}
	for _, dv := range v.Drives {
		link := firstOf(dv.Link.Kind, "plugged in")
		if dv.Link.Speed != "" {
			link += ", " + dv.Link.Speed
		}
		if !dv.SSD {
			link += ", not an SSD"
		}
		for _, vv := range dv.Volumes {
			add(dv.Name, vv, link)
		}
	}
	return out
}

// bigMounted says whether a drive is there at its mount point: what's there is on another drive than the folder it's
// in. An empty folder that macOS left behind is none. (A variable, for tests.)
var bigMounted = func(mount string) bool {
	at, ok := driveOf(mount)
	up, known := driveOf(filepath.Dir(mount))
	return ok && known && at != up
}

// bigMountOf is where the drive a path is on is mounted ("": this computer's own). (A variable, for tests.)
var bigMountOf = func(path string) string {
	if rest, ok := strings.CutPrefix(path, "/Volumes/"); ok && rest != "" {
		return "/Volumes/" + strings.SplitN(rest, "/", 2)[0]
	}
	return ""
}

func bigDriveName(mount string) string {
	if mount == "" {
		return "this computer's drive"
	}
	return filepath.Base(mount)
}

// there says whether a model's drive is plugged in, with its folder on it once that was made.
func (m *bigModel) there() bool {
	return m.Drive == "" || bigMounted(m.Drive) && (!m.Made || fileExists(m.Dir))
}

// lost says whether its drive is plugged in without the folder that was made on it: somebody deleted that, or this is
// another drive of that name.
func (m *bigModel) lost() bool {
	if !m.Made || m.Drive == "" || !bigMounted(m.Drive) {
		return false
	}
	_, err := os.Stat(m.Dir)
	return errors.Is(err, fs.ErrNotExist)
}

// onItsWay is what the other downloads still need on the drive mounted at to.
func (b *BigModels) onItsWay(to, but string) (n int64) {
	for _, m := range b.all() {
		if m.ID != but && m.Drive == to && m.State == bigGetting {
			n += m.bytes() - m.onDisk()
		}
	}
	return n
}

// free is the room on the drive mounted at to, in bytes, and whether that's known.
func (b *BigModels) free(to string) (int64, bool) {
	if to == "" {
		n := freeSpace(b.app.dataDir)
		return n, n > 0
	}
	size, free := volumeSpace(to)
	return free, size > 0
}

// noRoom says why a model that still needs so many bytes, the biggest of its files so big, can't go on the drive
// mounted at to ("" when it can).
func (b *BigModels) noRoom(to string, need int64, id string, biggest int64) string {
	if to != "" && !bigMounted(to) {
		return bigDriveName(to) + " isn't plugged in any more."
	}
	name := capFirst(bigDriveName(to))
	if to != "" && biggest > fat4GB && smallFilesOnly(to) {
		return name + "'s format can't hold files over 4 GB. Pick another drive."
	}
	if to != "" && !canWrite(to) {
		return name + " can't be written to."
	}
	free, known := b.free(to)
	spare, queued := copyMargin(need), b.onItsWay(to, id)
	if to == "" {
		spare = bigSpare
	}
	if short := need + queued + spare - free; known && short > 0 {
		why := fmt.Sprintf("%s hasn't room for it: it needs %s more", name, gbWords(short))
		switch {
		case queued > 0 && to == "":
			why += fmt.Sprintf(", with the other downloads and %s kept free for everything else", gbWords(spare))
		case queued > 0:
			why += ", with the other downloads"
		case to == "":
			why += fmt.Sprintf(", with %s kept free for everything else", gbWords(spare))
		}
		return why + "."
	}
	return ""
}

// places are the drives a model can go to, this computer's own first, and how much room it needs.
func (b *BigModels) places(ctx context.Context, id string) (need int64, out []bigPlace, err error) {
	m, err := b.planned(id)
	if err != nil {
		return 0, nil, err
	}
	need = m.bytes()
	free, _ := b.free("")
	b.mu.Lock()
	last := b.drive
	b.mu.Unlock()
	more := bigDrives(ctx, b.app.drives)
	slices.SortStableFunc(more, func(x, y bigPlace) int { // the quick ones first, then those with the most room
		return cmp.Or(cmp.Compare(y.Read, x.Read), cmp.Compare(y.Free, x.Free))
	})
	out = append([]bigPlace{{Name: "This computer's drive", Free: free, Read: b.app.drives.lastRead()}}, more...)
	for i := range out {
		out[i].Why, out[i].Last = b.noRoom(out[i].To, need, id, m.biggest()), out[i].To == last
	}
	return need, out, nil
}

// lastRead is how fast this computer's own drive read when it was last tested, in bytes a second (0: never).
func (d *DriveManager) lastRead() float64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.speeds["internal"].Read
}

// busy says whether something is being done with the drives: a stripe made, a model copied.
func (d *DriveManager) busy() bool {
	j := d.Job()
	return j != nil && j.State == "running"
}

// isPlace says whether to is where a drive is mounted that a model may go to: nothing else a page could name is.
func (b *BigModels) isPlace(ctx context.Context, to string) bool {
	return slices.ContainsFunc(bigDrives(ctx, b.app.drives), func(p bigPlace) bool { return p.To == to })
}

// mounted are the mount points of those volumes that are mounted.
func mounted(vols []VolumeView) (out []string) {
	for _, v := range vols {
		if v.Mount != "" {
			out = append(out, v.Mount)
		}
	}
	return out
}
