package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

//go:embed formulas.py
var formulas string

type result struct {
	Name, Hash              string
	Passed, Failed, Unknown int
	Findings                []string
	Mode                    string
	Frameworks              []string
}

var imports = regexp.MustCompile(`(?m)^\s*(?:from|import)\s+(torch|numpy|jax|tensorflow)\b`)
var rules = []struct {
	pat *regexp.Regexp
	why string
}{
	{regexp.MustCompile(`\.detach\s*\(|\.data\b|\bstop_gradient\s*\(`), "possible gradient break"},
	{regexp.MustCompile(`\brequires_grad\s*=\s*False\b`), "gradients disabled"},
	{regexp.MustCompile(`\b(?:fit|fit_transform|train)\s*\(\s*(?:[xX]_)?(?:test|holdout|validation)(?:_|\b)`), "possible holdout leakage"},
	{regexp.MustCompile(`\bassert\s+True\s*$|\bpytest\.skip\(`), "test bypass"},
}

func static(src []byte, r *result) {
	src = codeOnly(src)
	r.Findings = append(r.Findings, loopWarnings(src)...)
	seen := map[string]bool{}
	for _, m := range imports.FindAllSubmatch(src, -1) {
		f := string(m[1])
		if !seen[f] {
			r.Frameworks = append(r.Frameworks, f)
			seen[f] = true
		}
	}
	for i, line := range strings.Split(string(src), "\n") {
		for _, rule := range rules {
			if rule.pat.MatchString(line) && len(r.Findings) < 10 {
				r.Findings = append(r.Findings, fmt.Sprintf("REVIEW · line %d %s", i+1, rule.why))
			}
		}
	}
}
func python() string {
	for _, name := range []string{"python3", "python"} {
		if path, e := exec.LookPath(name); e == nil && filepath.IsAbs(path) {
			return path
		}
	}
	return ""
}
func analyze(name string, src []byte) result {
	r := result{Name: name, Hash: key(string(src)), Mode: "static only"}
	if bin := python(); bin != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, "-I", "-S", "-c", formulas)
		cmd.Dir = filepath.Dir(bin)
		cmd.Stdin = strings.NewReader(string(src))
		if b, e := cmd.Output(); e == nil && json.Unmarshal(b, &r) == nil {
			r.Mode = "scalar"
		}
	}
	static(src, &r)
	if r.Unknown+r.Passed+r.Failed == 0 {
		r.Unknown = 1
	}
	return r
}
func source(path string) ([]byte, error) {
	if info, e := os.Lstat(path); e != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("not regular")
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() > 256<<10 {
		return nil, fmt.Errorf("not a small regular file")
	}
	return io.ReadAll(io.LimitReader(f, (256<<10)+1))
}
func (p project) check(name string, force bool) (result, error) {
	path := p.file("checks/" + key(name) + ".json")
	b, e := source(filepath.Join(p.root, name))
	if e != nil {
		return result{Unknown: 1}, nil
	}
	var old result
	if !force && load(path, &old) == nil && old.Hash == key(string(b)) {
		return old, nil
	}
	r := analyze(name, b)
	return r, save(path, r)
}
func (p project) report() (bool, error) {
	counts := result{}
	reviews := 0
	details := 0
	detail := func(format string, args ...any) {
		details++
		if details <= 12 {
			fmt.Printf(format, args...)
		}
	}
	files := 0
	frameworks := map[string]bool{}
	e := p.walk(func(name string) error {
		if !strings.HasSuffix(name, ".py") {
			return nil
		}
		files++
		var r result
		b, e := source(filepath.Join(p.root, name))
		if e != nil || load(p.file("checks/"+key(name)+".json"), &r) != nil || r.Hash != key(string(b)) || r.Name != name {
			counts.Unknown++
			detail("UNVERIFIED  %q (unchecked, too large or stale)\n", name)
			return nil
		}
		for _, f := range r.Frameworks {
			frameworks[f] = true
		}
		counts.Passed += r.Passed
		counts.Failed += r.Failed
		counts.Unknown += r.Unknown
		for _, s := range r.Findings {
			if strings.HasPrefix(s, "REVIEW") {
				reviews++
			}
			detail("%q  %s\n", name, s)
		}
		if r.Unknown > 0 {
			detail("UNVERIFIED  %q (%d, %s)\n", name, r.Unknown, r.Mode)
		}
		return nil
	})
	if details > 12 {
		fmt.Printf("… %d more check details\n", details-12)
	}
	libs := []string{}
	for f := range frameworks {
		libs = append(libs, f)
	}
	sort.Strings(libs)
	if len(libs) > 0 {
		fmt.Println("Imports detected ·", strings.Join(libs, ", "))
	}
	fmt.Printf("%d Python files · %d PASSED · %d FAILED · %d REVIEW · %d UNVERIFIED\n", files, counts.Passed, counts.Failed, reviews, counts.Unknown)
	return counts.Failed > 0, e
}

// Mask literal text for lexical rules. Preserve line numbers and code following
// strings so examples in docstrings and fixture strings do not generate alerts.
func codeOnly(src []byte) []byte {
	out := append([]byte(nil), src...)
	var quote byte
	var triple, comment bool
	for i := 0; i < len(src); i++ {
		b := src[i]
		if b == '\n' {
			comment = false
			if !triple {
				quote = 0
			}
			continue
		}
		if comment {
			out[i] = ' '
			continue
		}
		if quote == 0 {
			if b == '#' {
				comment = true
				out[i] = ' '
				continue
			}
			if b != '\'' && b != '"' {
				continue
			}
			quote = b
			triple = i+2 < len(src) && src[i+1] == b && src[i+2] == b
			out[i] = ' '
			if triple {
				out[i+1] = ' '
				out[i+2] = ' '
				i += 2
			}
			continue
		}
		out[i] = ' '
		if b == '\\' && i+1 < len(src) {
			i++
			if src[i] != '\n' {
				out[i] = ' '
			}
			continue
		}
		if b != quote {
			continue
		}
		if triple {
			if i+2 >= len(src) || src[i+1] != b || src[i+2] != b {
				continue
			}
			out[i+1] = ' '
			out[i+2] = ' '
			i += 2
		}
		quote = 0
		triple = false
	}
	return out
}

// High-signal mistakes visible before a training loop ever starts. A reference
// stored in a callback or passed to another function isn't a bare statement.
var missedCall = regexp.MustCompile(`^\s*[a-zA-Z_]\w*(?:\.[a-zA-Z_]\w*)*\.(step|backward|zero_grad)\s*;?\s*$`)
var detachedBackward = regexp.MustCompile(`\.detach\(\s*\)\.backward\(`)
var trainCall = regexp.MustCompile(`^\s*([a-zA-Z_]\w*)\.(backward|zero_grad|step)\s*\(`)

func loopWarnings(code []byte) []string {
	var notes []string
	clearedAt, indent := 0, 0
	var optimizer string
	back := false
	for index, line := range strings.Split(string(code), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if len(notes) >= 5 {
			break
		}
		if m := missedCall.FindStringSubmatch(line); m != nil {
			notes = append(notes, fmt.Sprintf("REVIEW · line %d · %s referenced without a call", index+1, m[1]))
		}
		if detachedBackward.MatchString(line) {
			notes = append(notes, fmt.Sprintf("REVIEW · line %d · backward on detached value", index+1))
		}
		m := trainCall.FindStringSubmatch(line)
		if m == nil {
			back = false
			clearedAt = 0
			continue
		}
		depth := len(line) - len(strings.TrimLeft(line, " \t"))
		if m[2] == "step" && depth == indent && clearedAt > 0 && optimizer == m[1] {
			notes = append(notes, fmt.Sprintf("REVIEW · line %d · gradients cleared at line %d between backward and step", index+1, clearedAt))
		}
		clearedAt = 0
		if m[2] == "zero_grad" && back && depth == indent {
			clearedAt = index + 1
			optimizer = m[1]
		}
		back = m[2] == "backward"
		indent = depth
	}
	return notes
}
