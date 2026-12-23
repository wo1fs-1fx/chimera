package main

// Sound and video for convert_file. A Mac's own afconvert and avconvert do most of it (everything but MP3, and joining
// videos); ffmpeg does the rest where it's installed, and all of it elsewhere. A part of a sound, and several joined,
// go through plain sound samples, cut and put together here. A picture or a GIF of a video is drawn by the hidden
// Chrome when there's no ffmpeg.

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// soundArgs are afconvert's for each ending: the file's kind and what's in it.
var soundArgs = map[string][]string{
	".m4a": {"m4af", "aac"}, ".m4r": {"m4af", "aac"}, ".aac": {"adts", "aac"}, ".wav": {"WAVE", "LEI16"}, ".aiff": {"AIFF", "BEI16"},
	".caf": {"caff", "alac"}, ".flac": {"flac", "flac"}, // it knows Ogg by name, and fails at writing it
}

// Files the Mac's own programs read.
var (
	macSounds = strings.Fields(".mp3 .m4a .m4b .m4r .aac .wav .aif .aiff .aifc .caf .flac .amr .ac3 .ogg .oga .opus")
	macVideos = strings.Fields(".mp4 .mov .m4v .3gp")
)

// sound makes a sound, from a sound or a video's.
func (c *converting) sound() (string, error) {
	if err := c.partFits(); err != nil {
		return "", err
	}
	s := &c.src[0]
	if len(c.src) == 1 && c.ext == s.ext && c.from == 0 && c.till == 0 && s.kind == fileSound {
		return "", errors.New("nothing about it would change: give keep_from or keep_to for a part of it, join for more, or another ending")
	}
	mac := canUse("afconvert") && soundArgs[c.ext] != nil
	for _, s := range c.src {
		mac = mac && (s.kind == fileSound && slices.Contains(macSounds, s.ext) || s.kind == fileVideo && slices.Contains(macVideos, s.ext) && canUse("avconvert"))
	}
	if mac {
		out, err := c.macSound()
		var pe *programErr
		if err == nil || !errors.As(err, &pe) || !canUse("ffmpeg") {
			return out, err
		}
	}
	if !canUse("ffmpeg") {
		return "", fmt.Errorf("nothing on this computer reads a %s file: ffmpeg would, and it isn't installed", s.ext)
	}
	return c.ffmpegSound()
}

// partFits checks the part asked for against how long the first file is.
func (c *converting) partFits() error {
	if c.from == 0 && c.till == 0 {
		return nil
	}
	s := &c.src[0]
	if s.x.Secs == 0 {
		in, err := c.in(0)
		if err != nil {
			return err
		}
		s.x.Secs = c.playsFor(in)
	}
	if s.x.Secs > 0 && c.from >= s.x.Secs {
		return fmt.Errorf("`%s` is only %s long, so there's nothing after %s", s.name, clockWords(s.x.Secs), clockWords(c.from))
	}
	if s.x.Secs > 0 && c.till > s.x.Secs+0.5 {
		c.note("It's %s long, so it was kept to its end", clockWords(s.x.Secs))
		c.till = 0
	}
	end := c.till
	if end == 0 {
		end = s.x.Secs
	}
	if end > 0 {
		c.note("Kept: %s to %s%s", clockWords(c.from), clockWords(end), map[bool]string{true: " of `" + s.name + "`, and the others whole", false: ""}[len(c.src) > 1])
	}
	return nil
}

func (c *converting) macSound() (string, error) {
	out := c.made(c.ext)
	to := soundArgs[c.ext]
	var ins []string
	for i := range c.src {
		in, err := c.in(i)
		if err != nil {
			return "", err
		}
		if c.src[i].kind == fileVideo {
			if m := mp4Moov(in); m != nil && !bytes.Contains(m, []byte("soun")) {
				return "", fmt.Errorf("`%s` has no sound in it", c.src[i].name)
			}
			c.say("taking the sound out of %s…", shortLine(c.src[i].name, 40))
			m := c.made(".m4a")
			if _, err := c.program(mediaTime, c.percent("avconvert progress:"), "avconvert", "--source", in, "--output", m, "--preset", "PresetAppleM4A", "--progress"); err != nil {
				return "", err
			}
			if !fileExists(m) {
				return "", fmt.Errorf("`%s` has no sound in it", c.src[i].name)
			}
			in = m
		}
		ins = append(ins, in)
	}
	if len(ins) == 1 && c.from == 0 && c.till == 0 {
		_, err := c.program(mediaTime, nil, "afconvert", "-f", to[0], "-d", to[1], ins[0], out)
		return out, err
	}
	// A part, or several: as plain samples, which are cut and put together here.
	var waves []string
	for i, in := range ins {
		if len(ins) > 1 {
			c.say("reading %d of %d…", i+1, len(ins))
		}
		w := c.made(".wav")
		args := []string{"-f", "WAVE", "-d", "LEI16"}
		if len(ins) > 1 { // all alike
			args = []string{"-f", "WAVE", "-d", "LEI16@44100", "-c", "2"}
		}
		if _, err := c.program(mediaTime, nil, "afconvert", append(args, in, w)...); err != nil {
			return "", err
		}
		waves = append(waves, w)
	}
	whole := c.made(".wav")
	if err := joinWaves(waves, c.from, c.till, whole); err != nil {
		return "", err
	}
	if c.ext == ".wav" {
		return whole, nil
	}
	c.say("writing it…")
	_, err := c.program(mediaTime, nil, "afconvert", "-f", to[0], "-d", to[1], whole, out)
	return out, err
}

// waveOf is where a WAV file's samples are, and of what kind they are.
type waveOf struct {
	kind       [16]byte // as a plain WAV file says it: how many channels, how often in a second, how fine
	at, size   int64
	rate, each int64 // moments in a second, bytes in each
}

func readWave(f *os.File) (w waveOf, err error) {
	bad := errors.New("the sound couldn't be read")
	var h [12]byte
	if _, err := io.ReadFull(f, h[:]); err != nil || string(h[:4]) != "RIFF" || string(h[8:]) != "WAVE" {
		return w, bad
	}
	for at := int64(12); ; {
		var p [8]byte
		if _, err := f.ReadAt(p[:], at); err != nil {
			return w, bad
		}
		n := int64(binary.LittleEndian.Uint32(p[4:]))
		switch string(p[:4]) {
		case "fmt ":
			if n < 16 || n > 1024 {
				return w, bad
			}
			if _, err := f.ReadAt(w.kind[:], at+8); err != nil {
				return w, bad
			}
			binary.LittleEndian.PutUint16(w.kind[:], 1) // plain samples, which some write in a longer way
			w.rate, w.each = int64(binary.LittleEndian.Uint32(w.kind[4:])), int64(binary.LittleEndian.Uint16(w.kind[12:]))
		case "data":
			st, err := f.Stat()
			if err != nil || w.rate <= 0 || w.each <= 0 {
				return w, bad
			}
			w.at, w.size = at+8, min(n, st.Size()-at-8)
			return w, nil
		}
		at += 8 + n + n&1
	}
}

// joinWaves puts WAV files of one kind after each other, of the first only the part from from to till (0: its end).
func joinWaves(ins []string, from, till float64, out string) error {
	type part struct {
		f        *os.File
		at, size int64
	}
	var parts []part
	defer func() {
		for _, p := range parts {
			p.f.Close()
		}
	}()
	var first waveOf
	total := int64(0)
	for i, in := range ins {
		f, err := openFile(in)
		if err != nil {
			return err
		}
		parts = append(parts, part{f: f})
		w, err := readWave(f)
		if err != nil {
			return err
		}
		p := &parts[i]
		p.at, p.size = w.at, w.size/w.each*w.each
		if i == 0 {
			first = w
			start := min(int64(from*float64(w.rate))*w.each, p.size)
			end := p.size
			if till > 0 {
				end = min(int64(till*float64(w.rate))*w.each, p.size)
			}
			p.at, p.size = p.at+start, max(end-start, 0)
		} else if w.kind != first.kind {
			return errors.New("the sounds couldn't be brought to one kind")
		}
		total += p.size
	}
	if total > math.MaxUint32-1024 {
		return errors.New("together they're too long for one file here")
	}
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	defer f.Close()
	h := []byte("RIFF\x00\x00\x00\x00WAVEfmt ")
	h = binary.LittleEndian.AppendUint32(h, uint32(len(first.kind)))
	h = append(h, first.kind[:]...)
	h = append(h, "data"...)
	h = binary.LittleEndian.AppendUint32(h, uint32(total))
	binary.LittleEndian.PutUint32(h[4:], uint32(int64(len(h))-8+total))
	if _, err := f.Write(h); err != nil {
		return err
	}
	for _, p := range parts {
		if _, err := io.Copy(f, io.NewSectionReader(p.f, p.at, p.size)); err != nil {
			return err
		}
	}
	return f.Close()
}

var (
	percentRe  = regexp.MustCompile(`(\d{1,3})(?:\.\d+)?%`)
	afLongRe   = regexp.MustCompile(`estimated duration: ([\d.]+) sec`)
	ffLongRe   = regexp.MustCompile(`Duration: (\d+):(\d{2}):(\d{2}(?:\.\d+)?)`)
	ffVideoRe  = regexp.MustCompile(`Stream #0:.*Video:.*?[ ,](\d{2,5})x(\d{2,5})`)
	ffSoundRe  = regexp.MustCompile(`Stream #0:.*Audio:`)
	ffTurnedRe = regexp.MustCompile(`rotation of (-?\d+)`)
)

// percent puts a program's own progress on the status line, at most twice a second.
func (c *converting) percent(mark string) func(string) {
	last := time.Time{}
	return func(l string) {
		if m := percentRe.FindStringSubmatch(l); m != nil && strings.Contains(l, mark) && time.Since(last) > 500*time.Millisecond {
			last = time.Now()
			c.say("%s%%…", m[1])
		}
	}
}

// playsFor is how long a sound or a video is, in seconds (0 when nothing here says).
func (c *converting) playsFor(p string) float64 {
	var said strings.Builder
	hear := func(l string) { said.WriteString(l + "\n") }
	if canUse("afinfo") {
		_, _ = c.program(time.Minute, hear, "afinfo", p)
		if m := afLongRe.FindStringSubmatch(said.String()); m != nil {
			n, _ := strconv.ParseFloat(m[1], 64)
			return n
		}
	}
	if canUse("ffmpeg") {
		return c.ffmpegTold(p).secs
	}
	return 0
}

// video makes a video of another kind, size or length.
func (c *converting) video() (string, error) {
	if err := c.partFits(); err != nil {
		return "", err
	}
	s := &c.src[0]
	whole := c.from == 0 && c.till == 0
	if len(c.src) == 1 && whole && c.width == 0 && c.ext == s.ext {
		return "", errors.New("nothing about it would change: give a width for a smaller one, keep_from or keep_to for a part of it, or another ending")
	}
	if canUse("avconvert") && len(c.src) == 1 && slices.Contains(macVideos, s.ext) && slices.Contains([]string{".mp4", ".mov", ".m4v"}, c.ext) && !(c.width > 0 && canUse("ffmpeg")) {
		out, err := c.macVideo(whole)
		var pe *programErr
		if err == nil || !errors.As(err, &pe) || !canUse("ffmpeg") {
			return out, err
		}
	}
	if !canUse("ffmpeg") {
		return "", fmt.Errorf("nothing on this computer reads a %s video: ffmpeg would, and it isn't installed", s.ext)
	}
	return c.ffmpegVideo()
}

// macSizes are the widths avconvert makes, with its names for them.
var macSizes = []struct {
	wide int
	name string
}{{640, "Preset640x480"}, {960, "Preset960x540"}, {1280, "Preset1280x720"}, {1920, "Preset1920x1080"}, {3840, "Preset3840x2160"}}

func (c *converting) macVideo(whole bool) (string, error) {
	in, err := c.in(0)
	if err != nil {
		return "", err
	}
	run := func(preset string) (string, error) {
		out := c.made(c.ext)
		args := []string{"--source", in, "--output", out, "--preset", preset, "--progress"}
		if c.from > 0 {
			args = append(args, "--start", fmt.Sprintf("%.3f", c.from))
		}
		if c.till > 0 {
			args = append(args, "--duration", fmt.Sprintf("%.3f", c.till-c.from))
		}
		_, err := c.program(mediaTime, c.percent("avconvert progress:"), "avconvert", args...)
		if err == nil && !fileExists(out) {
			err = &programErr{name: "avconvert", err: errors.New("it made nothing")}
		}
		return out, err
	}
	if c.width > 0 {
		best := macSizes[0]
		for _, s := range macSizes {
			if max(s.wide-c.width, c.width-s.wide) < max(best.wide-c.width, c.width-best.wide) {
				best = s
			}
		}
		out, err := run(best.name)
		if err == nil {
			if w, _, _ := mp4Facts(out); w > 0 && w != c.width {
				c.note("This Mac makes videos about 640, 960, 1280, 1920 or 3840 pixels wide, so it's the nearest to %d", c.width)
			}
		}
		return out, err
	}
	if whole { // only another wrapping: as it is, without losing any of it
		if out, err := run("PresetPassthrough"); err == nil || c.ctx.Err() != nil {
			return out, err
		}
	}
	return run("PresetHighestQuality")
}

// ---------- ffmpeg ----------

// ffmpegTold is what ffmpeg says of a file.
type ffmpegTold struct {
	secs  float64
	w, h  int
	sound bool
}

func (c *converting) ffmpegTold(p string) (t ffmpegTold) {
	var said strings.Builder
	_, _ = c.program(time.Minute, func(l string) { said.WriteString(l + "\n") }, "ffmpeg", "-hide_banner", "-nostdin", "-protocol_whitelist", "file", "-i", p) // it ends with an error, having told
	s := said.String()
	if m := ffLongRe.FindStringSubmatch(s); m != nil {
		h, _ := strconv.Atoi(m[1])
		n, _ := strconv.Atoi(m[2])
		sec, _ := strconv.ParseFloat(m[3], 64)
		t.secs = float64(h*3600+n*60) + sec
	}
	if m := ffVideoRe.FindStringSubmatch(s); m != nil {
		t.w, _ = strconv.Atoi(m[1])
		t.h, _ = strconv.Atoi(m[2])
		if r := ffTurnedRe.FindStringSubmatch(s); r != nil && (strings.Contains(r[1], "90") || strings.Contains(r[1], "270")) {
			t.w, t.h = t.h, t.w
		}
	}
	t.sound = ffSoundRe.MatchString(s)
	return t
}

// ffmpeg runs it, with how far it is on the status line. secs is how long the new file will be.
func (c *converting) ffmpeg(secs float64, args ...string) error {
	last := time.Time{}
	each := func(l string) {
		us, ok := strings.CutPrefix(l, "out_time_us=")
		if n, err := strconv.ParseFloat(strings.TrimSpace(us), 64); ok && err == nil && secs > 0 && time.Since(last) > 500*time.Millisecond {
			last = time.Now()
			c.say("%d%%…", min(int(n/1e4/secs), 99))
		}
	}
	_, err := c.program(mediaTime, each, "ffmpeg", append([]string{"-hide_banner", "-nostdin", "-v", "error", "-progress", "pipe:1", "-nostats"}, args...)...)
	return err
}

// ffmpegIn is ffmpeg's way to open the i-th file, of the first only the part that's kept.
func (c *converting) ffmpegIn(i int) ([]string, float64, error) {
	in, err := c.in(i)
	if err != nil {
		return nil, 0, err
	}
	args := []string{"-protocol_whitelist", "file"} // nothing in it may send ffmpeg elsewhere
	secs := c.src[i].x.Secs
	if i == 0 && c.from > 0 {
		args, secs = append(args, "-ss", fmt.Sprintf("%.3f", c.from)), max(secs-c.from, 0)
	}
	if i == 0 && c.till > 0 {
		args, secs = append(args, "-t", fmt.Sprintf("%.3f", c.till-c.from)), c.till-c.from
	}
	return append(args, "-i", in), secs, nil
}

var ffmpegSounds = map[string][]string{
	".mp3": {"-c:a", "libmp3lame", "-q:a", "2"}, ".m4a": {"-c:a", "aac", "-b:a", "192k"}, ".m4r": {"-c:a", "aac", "-b:a", "192k", "-f", "ipod"}, ".aac": {"-c:a", "aac", "-b:a", "192k"},
	".wav": {"-c:a", "pcm_s16le"}, ".aiff": {"-c:a", "pcm_s16be"}, ".flac": {"-c:a", "flac"}, ".caf": {"-c:a", "alac"}, ".ogg": {"-c:a", "libvorbis", "-q:a", "6"}, ".opus": {"-c:a", "libopus", "-b:a", "128k"},
}

func (c *converting) ffmpegSound() (string, error) {
	var args []string
	total, joined := 0.0, ""
	for i := range c.src {
		in, secs, err := c.ffmpegIn(i)
		if err != nil {
			return "", err
		}
		args, total = append(args, in...), total+secs
		joined += fmt.Sprintf("[%d:a:0]aresample=44100,aformat=channel_layouts=stereo[a%d];", i, i)
	}
	out := c.made(c.ext)
	if len(c.src) == 1 {
		args = append(args, "-map", "0:a:0")
	} else {
		for i := range c.src {
			joined += fmt.Sprintf("[a%d]", i)
		}
		args = append(args, "-filter_complex", fmt.Sprintf("%sconcat=n=%d:v=0:a=1[a]", joined, len(c.src)), "-map", "[a]")
	}
	return out, c.ffmpeg(total, append(append(args, "-vn"), append(ffmpegSounds[c.ext], out)...)...)
}

func (c *converting) ffmpegVideo() (string, error) {
	var args []string
	total := 0.0
	var told []ffmpegTold
	for i := range c.src {
		in, secs, err := c.ffmpegIn(i)
		if err != nil {
			return "", err
		}
		t := c.ffmpegTold(in[len(in)-1])
		if t.w == 0 {
			return "", fmt.Errorf("`%s` has no picture in it, or it can't be read", c.src[i].name)
		}
		if secs == 0 {
			secs = t.secs
		}
		t.secs = secs
		args, told, total = append(args, in...), append(told, t), total+secs
	}
	even := func(n int) int { return max(n&^1, 2) }
	w := even(firstOver(c.width, told[0].w))
	h := even(int(math.Round(float64(told[0].h) * float64(w) / float64(told[0].w))))
	c.sizeNote(told[0].w)
	if len(c.src) == 1 {
		args = append(args, "-map", "0:v:0", "-map", "0:a:0?", "-vf", fmt.Sprintf("scale=%d:%d,setsar=1", w, h))
	} else { // all in the first one's size, with black beside what's narrower, and quiet where one has no sound
		var f, ends strings.Builder
		for i, t := range told {
			fmt.Fprintf(&f, "[%d:v:0]scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1,fps=30[v%d];", i, w, h, w, h, i)
			if t.sound {
				fmt.Fprintf(&f, "[%d:a:0]aresample=44100,aformat=channel_layouts=stereo[a%d];", i, i)
			} else {
				fmt.Fprintf(&f, "aevalsrc=0|0:s=44100:d=%.3f[a%d];", max(t.secs, 0.1), i)
			}
			fmt.Fprintf(&ends, "[v%d][a%d]", i, i)
		}
		args = append(args, "-filter_complex", fmt.Sprintf("%s%sconcat=n=%d:v=1:a=1[v][a]", f.String(), ends.String(), len(told)), "-map", "[v]", "-map", "[a]")
	}
	out := c.made(c.ext)
	if c.ext == ".webm" {
		args = append(args, "-c:v", "libvpx-vp9", "-crf", "33", "-b:v", "0", "-row-mt", "1", "-c:a", "libopus", "-b:a", "128k")
	} else {
		args = append(args, "-c:v", "libx264", "-preset", "fast", "-crf", "21", "-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "160k")
		if c.ext != ".mkv" {
			args = append(args, "-movflags", "+faststart")
		}
	}
	return out, c.ffmpeg(total, append(args, out)...)
}

// ---------- pictures of a video ----------

// frames makes a picture of a moment in a video, or a GIF of a part of it.
func (c *converting) frames() (string, error) {
	in, err := c.in(0)
	if err != nil {
		return "", err
	}
	s := &c.src[0]
	if s.x.Secs == 0 {
		s.x.Secs = c.playsFor(in)
	}
	if s.x.Secs > 0 && c.from >= s.x.Secs {
		return "", fmt.Errorf("`%s` is only %s long, so there's nothing at %s", s.name, clockWords(s.x.Secs), clockWords(c.from))
	}
	out := c.made(c.ext)
	if c.ext != ".gif" {
		if c.from == 0 {
			c.note("It's the video's first picture: keep_from says another moment, in seconds")
		} else {
			c.note("It's the picture at %s", clockWords(c.from))
		}
		if c.width > 0 && s.x.Width > 0 && s.x.Height > 0 {
			if _, err := highAt(s.x.Width, s.x.Height, c.width, stillMost(1), c.ext); err != nil {
				return "", err
			}
		}
		var one *image.NRGBA
		if err := c.stills(in, []float64{c.from}, c.width, func(img *image.NRGBA) { one = img }); err != nil {
			return "", err
		}
		if w := one.Bounds().Dx(); c.width == 0 && w*20 < s.x.Width*19 {
			c.note("The video is %s pixels wide, and a still of it made here %s", fmtNum(s.x.Width), fmtNum(w))
		}
		return out, c.writePicture(out, one)
	}
	end := c.till
	switch {
	case end > 0 && (s.x.Secs == 0 || end <= s.x.Secs):
	case s.x.Secs > 0:
		end = s.x.Secs
	default:
		end = c.from + 5
	}
	if c.till == 0 && end-c.from > 10 { // of a whole film, its beginning
		end = c.from + 6
		c.note("A GIF of all of it would be huge, so it's 6 seconds: keep_from and keep_to say which")
	}
	long := end - c.from
	if c.from > 0 || c.till > 0 {
		c.note("It shows %s to %s", clockWords(c.from), clockWords(end))
	}
	n := max(min(int(math.Ceil(long*12.5)), gifFrames), 1)
	if long > 15 {
		c.note("%s is long for a GIF, so it jumps a little", clockWords(long))
	}
	var at []float64
	for i := range n {
		at = append(at, c.from+long*float64(i)/float64(n))
	}
	wide := firstOver(c.width, min(gifWide, firstOver(s.x.Width, gifWide)))
	if s.x.Width > 0 && s.x.Height > 0 {
		if _, err := highAt(s.x.Width, s.x.Height, wide, stillMost(n), c.ext); err != nil {
			return "", fmt.Errorf("%d pictures of it, %s pixels wide, are more than a GIF made here holds: a smaller width would do", n, fmtNum(wide))
		}
	}
	var imgs []*image.Paletted
	if err := c.stills(in, at, wide, func(img *image.NRGBA) { imgs = append(imgs, gifPicture(img)) }); err != nil {
		return "", err
	}
	c.say("writing the GIF…")
	var b bytes.Buffer
	if err := writeGIF(&b, imgs, max(int(math.Round(long*100/float64(len(imgs)))), 4)); err != nil {
		return "", errors.New("it couldn't be written")
	}
	c.is = fmt.Sprintf("a GIF, %d × %d, %s long", imgs[0].Bounds().Dx(), imgs[0].Bounds().Dy(), clockWords(long))
	return out, os.WriteFile(out, b.Bytes(), 0o600)
}

// stillMost is how many pixels each of n pictures may have that are made together.
func stillMost(n int) float64 { return min(describePixMax, gifMost/float64(max(n, 1))) }

// stills gives each a video's pictures at some moments, w pixels wide (0: as wide as it is), one after another: all of
// them at once would be gigabytes.
func (c *converting) stills(in string, at []float64, w int, each func(*image.NRGBA)) error {
	if canUse("ffmpeg") {
		return c.ffmpegStills(in, at, w, each)
	}
	if canUse("avconvert") && !strings.HasSuffix(in, ".mp4") { // to a kind the hidden Chrome plays, only the part that's needed
		m, preset := c.made(".mp4"), "Preset1920x1080"
		if x := c.src[0].x; x.Width > 0 && max(x.Width, x.Height)*firstOver(w, x.Width)/x.Width > 1920 { // as sharp as it's asked for
			preset = "Preset3840x2160"
		}
		start := max(at[0]-1, 0)
		if _, err := c.program(mediaTime, c.percent("avconvert progress:"), "avconvert", "--source", in, "--output", m, "--preset", preset,
			"--start", fmt.Sprintf("%.3f", start), "--duration", fmt.Sprintf("%.3f", at[len(at)-1]-start+2), "--progress"); err == nil && fileExists(m) {
			in, at = m, slices.Clone(at)
			for i := range at {
				at[i] -= start
			}
		} else if c.ctx.Err() != nil {
			return c.ctx.Err()
		}
	}
	times, _ := json.Marshal(at)
	got, err := c.inChrome(convertTime, `<video id="v" muted playsinline preload="auto" crossorigin="anonymous" src="`+baseName(in)+`"></video>`, fmt.Sprintf(`(async () => {
  const v = document.getElementById("v"), at = %s, want = %d;
  const once = (what) => new Promise((ok, no) => { v.addEventListener(what, ok, { once: true }); v.addEventListener("error", () => no(new Error("unread")), { once: true }); setTimeout(() => no(new Error("unread")), 20000); });
  if (v.error) throw new Error("unread");
  if (v.readyState < 2) await once("loadeddata");
  const w = want || v.videoWidth, h = Math.max(1, Math.round(v.videoHeight * w / v.videoWidth));
  if (w * h > %.0f) throw new Error("too big");
  const c = document.createElement("canvas"); c.width = w; c.height = h;
  const g = c.getContext("2d"), out = []; g.imageSmoothingQuality = "high";
  for (const t of at) {
    const to = Math.min(t, Math.max(0, v.duration - 0.05));
    if (Math.abs(v.currentTime - to) > 0.001) { const there = once("seeked"); v.currentTime = to; await there; }
    g.drawImage(v, 0, 0, w, h);
    out.push(c.toDataURL("image/jpeg", at.length > 1 ? 0.9 : 0.97));
  }
  return JSON.stringify(out);
})()`, times, w, stillMost(len(at))))
	if err != nil {
		return err
	}
	var urls []string
	if json.Unmarshal([]byte(got), &urls) != nil || len(urls) != len(at) {
		return errors.New("the hidden Chrome couldn't draw it")
	}
	for _, u := range urls {
		data, err := dataURL(u, "image/jpeg")
		if err != nil {
			return err
		}
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return errors.New("the hidden Chrome couldn't draw it")
		}
		each(toNRGBA(img))
	}
	return nil
}

func (c *converting) ffmpegStills(in string, at []float64, w int, each func(*image.NRGBA)) error {
	args := []string{"-protocol_whitelist", "file", "-ss", fmt.Sprintf("%.3f", at[0])}
	filter := "null"
	if w > 0 {
		filter = fmt.Sprintf("scale=%d:-1:flags=lanczos", w)
	}
	n := len(at)
	if n > 1 {
		long := (at[1] - at[0]) * float64(n)
		args = append(args, "-t", fmt.Sprintf("%.3f", long))
		filter = fmt.Sprintf("fps=%.4f,%s", float64(n)/long, filter)
	}
	pattern := strings.TrimSuffix(c.made(".png"), ".png") + "-%04d.png"
	if err := c.ffmpeg(0, append(args, "-i", in, "-vf", filter, "-frames:v", fmt.Sprint(n), pattern)...); err != nil {
		return err
	}
	for i := 1; i <= n; i++ {
		img, err := decodeFile(fmt.Sprintf(pattern, i))
		if err != nil {
			if i == 1 {
				return errors.New("there's no picture at that moment")
			}
			break
		}
		each(toNRGBA(img))
	}
	return nil
}
