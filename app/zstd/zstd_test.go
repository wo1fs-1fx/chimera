package zstd

import (
	"bytes"
	"encoding/base64"
	"io"
	"math/rand"
	"os/exec"
	"strings"
	"testing"
)

// "Ollama, unpacked by Chimera itself.\n" forty times over, as the zstd command packs it (-19).
const packedWords = "KLUv/QRobQEARAJPbGxhbWEsIHVucGFja2VkIGJ5IENoaW1lcmEgaXRzZWxmLgoBAMzr/OoJpvNvwg=="

func unpack(t *testing.T, packed []byte) []byte {
	t.Helper()
	b, err := io.ReadAll(NewReader(bytes.NewReader(packed)))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAKnownFrameUnpacks(t *testing.T) {
	packed, err := base64.StdEncoding.DecodeString(packedWords)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(unpack(t, packed)), strings.Repeat("Ollama, unpacked by Chimera itself.\n", 40); got != want {
		t.Fatalf("got %q", got)
	}
}

// What the zstd command packs, at the levels and with the window Ollama's archives have, comes out as
// it went in.
func TestWhatTheZstdCommandPacksComesOutTheSame(t *testing.T) {
	zstd, err := exec.LookPath("zstd")
	if err != nil {
		t.Skip("no zstd command here")
	}
	r := rand.New(rand.NewSource(1))
	noise := make([]byte, 1<<20)
	r.Read(noise)
	words := strings.Fields("the model runs on this computer and its answer comes back a token at a time")
	var text bytes.Buffer
	for text.Len() < 2<<20 {
		text.WriteString(words[r.Intn(len(words))])
		text.WriteByte(" \n"[r.Intn(8)/7])
	}
	far := append(append(append([]byte{}, noise...), text.Bytes()...), noise...) // a match 3 MB back
	for name, in := range map[string][]byte{
		"nothing": {}, "one byte": {7}, "zeros": make([]byte, 1<<20), "noise": noise, "text": text.Bytes(), "far": far,
	} {
		for _, args := range [][]string{{"-1"}, {"-3"}, {"-19"}, {"--ultra", "-22", "--zstd=wlog=23"}, {"-3", "--no-check"}} {
			cmd := exec.Command(zstd, append(args, "-q", "-c")...)
			cmd.Stdin = bytes.NewReader(in)
			packed, err := cmd.Output()
			if err != nil {
				t.Fatal(name, args, err)
			}
			if got := unpack(t, packed); !bytes.Equal(got, in) {
				t.Errorf("%s with %v: %d bytes came out of %d, or others", name, args, len(got), len(in))
			}
		}
	}
}

// A file cut off, or with a byte wrong, is an error, never a crash or an answer that looks whole.
func TestADamagedFrameIsAnError(t *testing.T) {
	packed, _ := base64.StdEncoding.DecodeString(packedWords)
	whole := unpack(t, packed)
	for n := 1; n < len(packed); n++ {
		if b, err := io.ReadAll(NewReader(bytes.NewReader(packed[:n]))); err == nil && len(b) == len(whole) {
			t.Errorf("cut off after %d bytes it still read as whole", n)
		}
	}
	for i := range packed {
		bad := bytes.Clone(packed)
		bad[i] ^= 0x41
		if b, err := io.ReadAll(NewReader(bytes.NewReader(bad))); err == nil && !bytes.Equal(b, whole) {
			t.Errorf("byte %d changed: other bytes came out, and no error", i)
		}
	}
}
