package main

import (
	"math"
	"strings"
	"testing"
)

func bigBuildOf(t *testing.T, id, build string) bigBuild {
	t.Helper()
	for _, o := range bigOffers() {
		for _, b := range o.Builds {
			if o.ID == id && (build == "" || b.Build == build) {
				return b
			}
		}
	}
	t.Fatalf("no %s %s in the list", id, build)
	return bigBuild{}
}

// The rule gives the table it was made with, for Macs of 16 to 96 GB and a PC. (Its columns were worked out with the
// drive speeds given here: 3 GB a second for a plain M chip's small Mac, and 6 to 7 for the others.)
func TestTheRuleForHowABigModelDoes(t *testing.T) {
	macs := []struct{ ram, drive float64 }{{16, 3}, {24, 6}, {36, 6.5}, {48, 7}, {64, 7}, {96, 7.1}}
	for _, c := range []struct {
		id, build string
		want      []float64
	}{
		{"qwen3.8-flash-next", "small", []float64{7, 16, 21, 26, 31, -1}},
		{"qwen3.8-flash-next", "big", []float64{-1, -1, -1, -1, -1, 24}},
		{"qwen4-35b", "", []float64{26, 50, 61, 61, 61, 61}},
		{"deepseek-v4.1-flash", "", []float64{1.6, 5, 6, 7, 9, 11}},
		{"mistral-5-nano", "", []float64{5, 13, 18, 22, 27, 37}},
	} {
		m := bigBuildOf(t, c.id, c.build).size()
		for i, mac := range macs {
			if c.want[i] < 0 { // the other build is for that Mac
				continue
			}
			got := bigFitOf(m, bigBudget(SysInfo{OS: "macOS", RAMGB: mac.ram}), mac.drive).Tokens
			if c.want[i] < 2 && math.Abs(got-c.want[i]) > 0.05 || c.want[i] >= 2 && math.Round(got) != c.want[i] {
				t.Errorf("%s on a Mac with %.0f GB: %.2f tokens a second, want %v", c.id, mac.ram, got, c.want[i])
			}
			// With only what InferSSD says of a file (its experts, and what a token uses of them) it's about the same.
			m.Of, m.Use = 0, 0
			if near := bigFitOf(m, bigBudget(SysInfo{OS: "macOS", RAMGB: mac.ram}), mac.drive).Tokens; math.Abs(near-got) > 0.06*got {
				t.Errorf("%s on a Mac with %.0f GB, from its file alone: %.2f, want about %.2f", c.id, mac.ram, near, got)
			}
			m = bigBuildOf(t, c.id, c.build).size()
		}
	}
	pc := SysInfo{OS: "Windows", RAMGB: 32, GPUs: []GPUInfo{{Name: "NVIDIA GeForce RTX 5060", VRAMGB: 8}}}
	for id, want := range map[string]float64{"qwen3.8-flash-next": 21, "qwen4-35b": 61, "deepseek-v4.1-flash": 6, "mistral-5-nano": 18} {
		if got := bigFitOf(bigBuildOf(t, id, "").size(), bigBudget(pc), bigDrive(pc)).Tokens; math.Round(got) != want {
			t.Errorf("%s on a PC with 32 GB and a card of 8: %.2f, want %v", id, got, want)
		}
	}
}

func TestWhatFitsIsSlowOrTooBig(t *testing.T) {
	mac := func(ram float64, chip string) SysInfo { return SysInfo{OS: "macOS", RAMGB: ram, Chip: chip} }
	state := func(id string, s SysInfo) (string, bigFit) {
		f := bigFitOf(bigBuildOf(t, id, "").size(), bigBudget(s), bigDrive(s))
		return f.State, f
	}
	for _, c := range []struct {
		id   string
		mac  SysInfo
		want string
	}{
		{"qwen3.8-flash-next", mac(24, "Apple M4 Pro"), "comfortable"},
		{"qwen3.8-flash-next", mac(16, "Apple M4"), "slow"},
		{"qwen4-35b", mac(16, "Apple M1"), "comfortable"},
		{"deepseek-v4.1-flash", mac(48, "Apple M5 Max"), "slow"},
		{"deepseek-v4.1-flash", mac(16, "Apple M4"), "too_big"},
		{"qwen4-35b", mac(8, "Apple M2"), "too_big"},
		{"qwen4-35b", SysInfo{}, "unknown"},
	} {
		if got, f := state(c.id, c.mac); got != c.want {
			t.Errorf("%s on %.0f GB (%s): %s (%.1f tokens a second), want %s", c.id, c.mac.RAMGB, c.mac.Chip, got, f.Tokens, c.want)
		}
	}
	if _, f := state("deepseek-v4.1-flash", mac(16, "Apple M4")); bigTooBig(f) != "Too big for this computer: it needs 10 GB of memory, and 8 GB is free for it." {
		t.Error(bigTooBig(f))
	}
	// One that has the memory and only the drive in its way isn't said to lack memory.
	usb := bigFitOf(bigBuildOf(t, "deepseek-v4.1-flash", "").size(), bigBudget(mac(24, "")), 0.5)
	if w := bigTooBig(usb); usb.State != "too_big" || strings.Contains(w, "memory") || !strings.HasSuffix(w, "a word a second.") {
		t.Errorf("%s: %s", usb.State, w)
	}
	for tok, want := range map[float64]string{0.4: "less than a word a second", 1.6: "about a word a second", 16: "about 12 words a second"} {
		if got := bigWords(tok); got != want {
			t.Errorf("%v tokens a second: %q, want %q", tok, got, want)
		}
	}
	for ram, want := range map[float64]int{16: 8, 24: 12, 36: 18, 96: 48} {
		if got := bigCapGB(mac(ram, "")); got != want {
			t.Errorf("a Mac with %.0f GB gives a big model %d, want %d", ram, got, want)
		}
	}
}

// A chat starts with a window for this computer's memory, and grows to one that takes a quarter of what the model gets.
func TestTheWindowsOfABigModel(t *testing.T) {
	for _, c := range []struct {
		ram, kv             float64
		made, stretch       int
		start, most, answer int
	}{
		{16, 31e3, 262144, 0, 32768, 65536, 16384},
		{24, 31e3, 262144, 0, 32768, 65536, 16384},
		{36, 31e3, 262144, 524288, 65536, 131072, 32768},
		{64, 31e3, 262144, 0, 131072, 262144, 65536},
		{96, 22e3, 1048576, 0, 131072, 262144, 65536},
		{16, 8e3, 1048576, 0, 32768, 262144, 16384},
		{16, 0, 1048576, 0, 32768, 32768, 16384},          // nobody measured it: carefully
		{96, 31e3, 16384, 0, 16384, 16384, 8192},          // made for no more
		{96, 31e3, 262144, 524288, 131072, 262144, 65536}, // twice what it was made for would be more than a quarter
		{128, 31e3, 262144, 524288, 131072, 524288, 65536},
		{128, 31e3, 262144, 0, 131072, 262144, 65536},
	} {
		start, most, answer := bigWindows(c.ram, bigBudget(SysInfo{OS: "macOS", RAMGB: c.ram}), c.kv, c.made, c.stretch)
		if start != c.start || most != c.most || answer != c.answer {
			t.Errorf("%.0f GB, %.0f bytes a token, made for %d: %d to %d, answers of %d; want %d to %d, %d", c.ram, c.kv, c.made, start, most, answer, c.start, c.most, c.answer)
		}
	}
}
