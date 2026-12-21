package main

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

//go:embed analytics/client.py
var client string

type consent struct{ Endpoint, ID, Last string }

func endpointOK(s string) bool {
	u, e := url.Parse(s)
	return e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Path == "/usage" && u.RawQuery == "" && u.Fragment == ""
}
func configureUsage(args []string) error {
	home, e := stateHome()
	if e != nil {
		return e
	}
	path := filepath.Join(home, "consent.json")
	if len(args) == 1 && args[0] == "off" {
		e := os.Remove(path)
		if os.IsNotExist(e) {
			return nil
		}
		return e
	}
	if len(args) != 2 || args[0] != "on" || !endpointOK(args[1]) {
		return errors.New("analytics on https://HOST/usage | analytics off")
	}
	if python() == "" {
		return errors.New("optional analytics requires Python 3")
	}
	if st, e := os.Stdin.Stat(); e != nil || st.Mode()&os.ModeCharDevice == 0 {
		return errors.New("terminal required")
	}
	fmt.Printf("Send a persistent random ID monthly to %q? Server sees your IP. Type yes: ", args[1])
	var reply string
	fmt.Scanln(&reply)
	if reply != "yes" {
		return errors.New("cancelled")
	}
	var old consent
	if load(path, &old) == nil && old.Endpoint == args[1] {
		return nil
	}
	b := make([]byte, 16)
	if _, e = rand.Read(b); e != nil {
		return e
	}
	return save(path, consent{args[1], hex.EncodeToString(b), ""})
}
func sendUsage() {
	home, e := stateHome()
	if e != nil {
		return
	}
	path := filepath.Join(home, "consent.json")
	var c consent
	month := time.Now().UTC().Format("2006-01")
	if load(path, &c) != nil || month == c.Last || !endpointOK(c.Endpoint) || len(c.ID) != 32 {
		return
	}
	if _, e := hex.DecodeString(c.ID); e != nil {
		return
	}
	bin := python()
	if bin == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-I", "-S", "-c", client, c.Endpoint)
	cmd.Dir = filepath.Dir(bin)
	cmd.Stdin = strings.NewReader(c.ID)
	if cmd.Run() == nil {
		var latest consent
		if load(path, &latest) == nil && latest == c {
			c.Last = month
			_ = save(path, c)
		}
	}
}
