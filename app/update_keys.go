package main

// The keys Chimera takes updates from. An update is signed with a private key (Ed25519) that only the
// person who builds Chimera has; every build carries the public halves it accepts. The private key is
// never in the source, in a build or in a log. build.sh, given UPDATE_KEY=<its file>, puts the public
// half into the builds it makes and signs the update made from them.
//
//	chimera --update-key make <file>    makes a key pair
//	chimera --update-key public <file>  prints its public half

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
)

// updateKeys are the public keys every build accepts, in base64. There's none yet: a build made
// without UPDATE_KEY takes no updates, and says so.
var updateKeys = []string{}

// updateKeyExtra is one more, put in as a build is made (-X main.updateKeyExtra=<base64>).
var updateKeyExtra string

const updateKeyWord = "chimera-update-private-key-v1"

// acceptedUpdateKeys are the keys this build takes updates from.
func acceptedUpdateKeys() []ed25519.PublicKey {
	var out []ed25519.PublicKey
	for _, k := range append(append([]string{}, updateKeys...), updateKeyExtra) {
		if b, err := base64.StdEncoding.DecodeString(k); err == nil && len(b) == ed25519.PublicKeySize {
			out = append(out, ed25519.PublicKey(b))
		}
	}
	return out
}

// updateKeyID names a public key in a few letters.
func updateKeyID(k ed25519.PublicKey) string {
	sum := sha256.Sum256(k)
	return hex.EncodeToString(sum[:4])
}

func publicWords(k ed25519.PrivateKey) string {
	return base64.StdEncoding.EncodeToString(k.Public().(ed25519.PublicKey))
}

// makeUpdateKey writes a new private key to a file that isn't there yet, for its owner alone.
func makeUpdateKey(file string) (ed25519.PrivateKey, error) {
	f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) {
		return nil, fmt.Errorf("%s is there already, and it isn't written over: a key that's lost can't be made again", file)
	}
	if err != nil {
		return nil, err
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err == nil {
		_, err = fmt.Fprintf(f, "# Chimera's update key. Whoever has this file can put programs on your computers: keep it to yourself.\n%s %s\n",
			updateKeyWord, base64.StdEncoding.EncodeToString(key.Seed()))
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(file)
		return nil, err
	}
	return key, nil
}

// readUpdateKey reads a private key's file, if nobody else on this computer can.
func readUpdateKey(file string) (ed25519.PrivateKey, error) {
	fi, err := os.Stat(file)
	if err != nil {
		return nil, err
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("%s can be read by others on this computer. Keep it to yourself first: chmod 600 %s", file, file)
	}
	if fi.Size() > 4096 {
		return nil, fmt.Errorf("%s isn't an update key", file)
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(string(b), "\n") {
		word, key, _ := strings.Cut(strings.TrimSpace(line), " ")
		if word != updateKeyWord {
			continue
		}
		if seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(key)); err == nil && len(seed) == ed25519.SeedSize {
			return ed25519.NewKeyFromSeed(seed), nil
		}
	}
	return nil, fmt.Errorf("%s isn't an update key", file)
}
