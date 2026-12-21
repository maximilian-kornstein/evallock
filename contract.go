package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Examples are data. Neither the contract nor the code under review is run.
type example struct {
	File     string     `json:"file"`
	Function string     `json:"function"`
	Inputs   []*float64 `json:"inputs"`
	Expected *float64   `json:"expected"`
}
type contract struct {
	Goal     string    `json:"goal,omitempty"`
	Examples []example `json:"examples,omitempty"`
}
type config struct {
	contract
	Protect []string `json:"protect"`
}

func decodeStrict(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("trailing data")
	}
	return nil
}
func validPath(n string) bool {
	return n != "." && filepath.IsLocal(n) && filepath.ToSlash(filepath.Clean(n)) == n && !strings.ContainsAny(n, "\\\x00")
}
func (c contract) validate() error {
	if len(c.Goal) > 512 || len(c.Examples) > 128 {
		return errors.New("limit of 512 goal bytes and 128 examples")
	}
	for i, x := range c.Examples {
		if !validPath(x.File) || !strings.HasSuffix(x.File, ".py") || x.Function == "" || x.Expected == nil || x.Inputs == nil || len(x.Inputs) > 16 {
			return fmt.Errorf("invalid example %d", i+1)
		}
		for _, n := range x.Inputs {
			if n == nil {
				return fmt.Errorf("missing input for example %d", i+1)
			}
		}
	}
	return nil
}
func (p project) config() (cfg config, err error) {
	path := filepath.Join(p.root, ".evallock.json")
	st, e := os.Lstat(path)
	if os.IsNotExist(e) {
		return cfg, nil
	}
	if e != nil || !st.Mode().IsRegular() || st.Size() > 65536 {
		return cfg, errors.New("invalid .evallock.json")
	}
	data, e := os.ReadFile(path)
	if e != nil {
		return cfg, e
	}
	if e = decodeStrict(data, &cfg); e != nil {
		return cfg, fmt.Errorf(".evallock.json: %w", e)
	}
	for _, n := range cfg.Protect {
		if !validPath(n) {
			return cfg, fmt.Errorf("invalid protected file %q", n)
		}
	}
	return cfg, cfg.validate()
}
func (p project) examples(c contract) (bad, unknown []string) {
	if len(c.Examples) == 0 {
		return
	}
	if e := c.validate(); e != nil {
		return nil, []string{e.Error()}
	}
	bin := python()
	if bin == "" {
		return nil, []string{"required examples need Python 3"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	groups := map[string][]example{}
	for _, x := range c.Examples {
		groups[x.File] = append(groups[x.File], x)
	}
	for name, examples := range groups {
		label := fmt.Sprintf("required examples in %q", name)
		path := filepath.Join(p.root, name)
		real, e := resolve(path)
		if e != nil || relative(p.root, real) != name {
			unknown = append(unknown, label+" redirected")
			continue
		}
		src, e := source(path)
		if e != nil {
			unknown = append(unknown, label+" missing or too large")
			continue
		}
		b, e := json.Marshal(examples)
		if e != nil {
			unknown = append(unknown, label+" invalid")
			continue
		}
		cmd := exec.CommandContext(ctx, bin, "-I", "-S", "-c", formulas, "examples")
		cmd.Dir = filepath.Dir(bin)
		cmd.Stdin = io.MultiReader(bytes.NewReader(b), strings.NewReader("\n"), bytes.NewReader(src))
		out, e := cmd.Output()
		var results []string
		if e != nil || json.Unmarshal(out, &results) != nil || len(results) != len(examples) {
			unknown = append(unknown, label+" unavailable or timed out")
			continue
		}
		for i, s := range results {
			x := examples[i]
			where := fmt.Sprintf("%q %q example %d", name, x.Function, i+1)
			switch s {
			case "pass":
			case "unknown":
				unknown = append(unknown, where+" missing, ambiguous or unsupported")
			default:
				bad = append(bad, where+" "+s)
			}
		}
	}
	sort.Strings(bad)
	sort.Strings(unknown)
	return
}

// A reviewer can pin a policy in a separate, read-only CI environment.
// Gate never loads the candidate's local cache, baseline or config.
type policy struct {
	Version int               `json:"version"`
	Files   map[string]string `json:"files"`
	contract
}

func (p project) gate(action string) error {
	var rule policy
	var hooks string
	if action == "seal" {
		m, e := p.manifest()
		if e != nil {
			return e
		}
		rule = policy{1, m.Files, m.Contract}
		hooks = m.Hooks
	} else {
		if len(os.Args) != 3 {
			return errors.New("gate requires the path to a trusted policy")
		}
		file, e := resolve(os.Args[2])
		if e != nil {
			return e
		}
		if relative(p.root, file) != "" {
			return errors.New("keep the trusted policy outside the candidate checkout")
		}
		data, e := os.ReadFile(file)
		if e != nil {
			return e
		}
		if e = decodeStrict(data, &rule); e != nil {
			return e
		}
	}
	if rule.Version != 1 || rule.Files[".evallock.json"] == "" || len(rule.Examples) == 0 || strings.TrimSpace(rule.Goal) == "" {
		return errors.New("a goal, pinned files and at least one required example are mandatory")
	}
	if e := rule.validate(); e != nil {
		return e
	}
	for n, v := range rule.Files {
		if !validPath(n) || len(v) != 64 {
			return fmt.Errorf("full fingerprint required for %q", n)
		}
	}
	m := baseline{Root: p.root, Files: rule.Files, Contract: rule.contract, Hooks: hooks}

	bad, unknown := p.audit(m, true)
	if len(bad)+len(unknown) > 0 {
		for _, s := range preview(bad) {
			fmt.Fprintln(os.Stderr, "FAILED", s)
		}
		for _, s := range preview(unknown) {
			fmt.Fprintln(os.Stderr, "UNVERIFIED", s)
		}
		return errors.New("release criteria unmet")
	}
	if action == "seal" {
		return json.NewEncoder(os.Stdout).Encode(rule)
	}
	fmt.Printf("PASSED  %q · %d required examples · %d protected files\n", rule.Goal, len(rule.Examples), len(rule.Files))
	return nil
}
