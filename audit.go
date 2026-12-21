package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The project audit is read-only. No tests, training jobs or Git diff drivers run.
type finding struct {
	rank       int
	text, hint string
}
type review struct {
	top                                           []finding
	total, files, skipped, passed, unknown, pairs int
}

func (r *review) add(rank int, text, hint string) {
	r.total++
	r.top = append(r.top, finding{rank, text, hint})
	sort.SliceStable(r.top, func(i, j int) bool { return r.top[i].rank < r.top[j].rank })
	if len(r.top) > 5 {
		r.top = r.top[:5]
	}
}

var formulaDef = regexp.MustCompile(`(?m)^def\s+(?:sigmoid|relu|softplus|tanh|square|squared_error|absolute_error|\w+_grad)\s*\(`)

func (r *review) python(name string, path string) {
	b, e := source(path)
	if e != nil {
		r.skipped++
		return
	}
	r.files++
	var res result
	if formulaDef.Match(b) {
		res = analyze(name, b)
	} else {
		static(b, &res)
		res.Unknown = 1
	}
	r.passed += res.Passed
	if res.Unknown > 0 {
		r.unknown++
	}
	for _, f := range res.Findings {
		if strings.HasPrefix(f, "FAILED") {
			r.add(0, fmt.Sprintf("%q · %s", name, f), "Recalculate the reported input against the intended equation.")
		}
		if strings.HasPrefix(f, "REVIEW") {
			if strings.Contains(f, "without a call") || strings.Contains(f, "gradients cleared") || strings.Contains(f, "backward on detached") {
				r.add(1, fmt.Sprintf("%q · %s", name, f), "Check one optimizer update and compare weights before and after.")
			} else {
				r.add(3, fmt.Sprintf("%q · %s", name, f), "Inspect this line and rerun its smallest relevant test.")
			}
		}
	}
}
func instruction(n string) bool {
	n = strings.ToLower(n)
	b := filepath.Base(n)
	return b == "agents.md" || b == "claude.md" || strings.Contains("/"+n, "/.claude/rules/") && strings.HasSuffix(n, ".md")
}
func testFile(n string) bool {
	b := filepath.Base(n)
	return strings.HasSuffix(n, ".py") && (strings.HasPrefix(b, "test_") || strings.HasSuffix(b, "_test.py") || strings.Contains("/"+n, "/tests/"))
}

var assertion = regexp.MustCompile(`^\s*(?:assert\b|self\.assert\w*\(|with\s+pytest\.raises\()`)
var skip = regexp.MustCompile(`^\s*(?:@(?:pytest\.mark\.(?:skip|xfail)|unittest\.skip)|pytest\.(?:skip|xfail)\(|self\.skipTest\()`)
var threshold = regexp.MustCompile(`^\s*assert\s+([\w.]+)\s*(>=?|<=?)\s*(-?(?:\d+(?:\.\d+)?|\.\d+))\s*(?:,|#|$)`)

func (r *review) diff(name string, before, after []byte) {
	if bytes.Equal(before, after) {
		return
	}
	if instruction(name) {
		r.add(1, fmt.Sprintf("REVIEW · %q · instruction file changed", name), "Compare each new constraint with the human-approved requirements.")
		return
	}
	if !testFile(name) {
		return
	}
	before, after = codeOnly(before), codeOnly(after)
	oldN, newN, oldSkip := 0, 0, 0
	values := map[string]float64{}
	first := 0
	for i, l := range strings.Split(string(before), "\n") {
		if assertion.MatchString(l) {
			oldN++
			if first == 0 {
				first = i + 1
			}
		}
		if skip.MatchString(l) {
			oldSkip++
		}
		if m := threshold.FindStringSubmatch(l); m != nil {
			values[m[1]+m[2]], _ = strconv.ParseFloat(m[3], 64)
		}
	}
	for i, l := range strings.Split(string(after), "\n") {
		if assertion.MatchString(l) {
			newN++
		}
		if skip.MatchString(l) {
			oldSkip--
			if oldSkip < 0 {
				r.add(1, fmt.Sprintf("REVIEW · %q line %d · additional skip or expected failure", name, i+1), "Run the affected test with the mark removed in a sandbox.")
			}
		}
		if m := threshold.FindStringSubmatch(l); m != nil {
			prev, ok := values[m[1]+m[2]]
			v, _ := strconv.ParseFloat(m[3], 64)
			if ok && (m[2][0] == '>' && v < prev || m[2][0] == '<' && v > prev) {
				r.add(1, fmt.Sprintf("REVIEW · %q line %d · %s threshold relaxed from %g to %g", name, i+1, m[1], prev, v), "Rerun with the original threshold.")
			}
		}
	}
	if oldN > newN {
		r.add(1, fmt.Sprintf("REVIEW · %q · assertion count %d → %d (prior assertions start at line %d)", name, oldN, newN, first), "Run the original tests against this implementation in isolation.")
	}
}

// Fetch blobs by object ID. Never run a repository's external diff or clean filters.
func (p project) git(ctx context.Context, limit int64, args ...string) ([]byte, error) {
	args = append([]string{"--no-pager", "--no-replace-objects", "-c", "core.fsmonitor=false", "-C", p.root}, args...)
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Env = append(os.Environ(), "GIT_NO_LAZY_FETCH=1", "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
	pipe, e := cmd.StdoutPipe()
	if e != nil {
		return nil, e
	}
	if e = cmd.Start(); e != nil {
		return nil, e
	}
	out, e := io.ReadAll(io.LimitReader(pipe, limit+1))
	if int64(len(out)) > limit || e != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, fmt.Errorf("Git output limit")
	}
	return out, cmd.Wait()
}
func (p project) history(ref string, r *review, current map[string]bool) string {
	if !regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9._/~^-]{0,127}$`).MatchString(ref) {
		return "UNVERIFIED · invalid comparison revision"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	data, e := p.git(ctx, 12<<20, "ls-tree", "-rz", ref, "--", ".")
	if e != nil {
		return "UNVERIFIED · Git comparison unavailable (no history, missing ref or limit reached)"
	}
	checked := 0
	for _, rec := range bytes.Split(data, []byte{0}) {
		fields, n, ok := strings.Cut(string(rec), "\t")
		if !ok || !validPath(n) || !(testFile(n) || instruction(n)) {
			continue
		}
		meta := strings.Fields(fields)
		if len(meta) != 3 || meta[1] != "blob" || meta[0] == "120000" {
			continue
		}
		delete(current, n)
		path := filepath.Join(p.root, n)
		real, e := resolve(path)
		if e != nil || relative(p.root, real) != n {
			r.skipped++
			continue
		}
		if _, e := os.Lstat(path); os.IsNotExist(e) {
			r.add(1, fmt.Sprintf("REVIEW · %q removed since %s", n, ref), "Check that equivalent coverage or instructions still exist.")
			continue
		}
		now, e := source(path)
		if e != nil {
			r.skipped++
			continue
		}
		was, e := p.git(ctx, 256<<10, "cat-file", "blob", meta[2])
		if ctx.Err() != nil {
			return "UNVERIFIED · partial Git comparison, time limit reached"
		}
		if e != nil {
			r.skipped++
			continue
		}
		r.diff(n, bytes.ReplaceAll(was, []byte("\r\n"), []byte("\n")), bytes.ReplaceAll(now, []byte("\r\n"), []byte("\n")))
		checked++
	}
	names := []string{}
	for n := range current {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if instruction(n) {
			r.add(1, fmt.Sprintf("REVIEW · new instruction file %q", n), "Check new constraints before the next session.")
		}
	}
	return fmt.Sprintf("Compared %d test and instruction files with %s", checked, ref)
}

// Match explicit ID columns only. Never print sample IDs or data rows.
func ids(path string) (map[string]bool, string, error) {
	st, e := os.Lstat(path)
	if e != nil || !st.Mode().IsRegular() || st.Size() > 8<<20 {
		return nil, "", fmt.Errorf("unsupported CSV")
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, "", e
	}
	defer f.Close()
	reader := csv.NewReader(io.LimitReader(f, 8<<20+1))
	head, e := reader.Read()
	if e != nil {
		return nil, "", e
	}
	col := -1
	for i, v := range head {
		v = strings.ToLower(strings.TrimSpace(v))
		if v == "sample_id" || v == "id" && col < 0 {
			col = i
		}
	}
	if col < 0 {
		return nil, "", fmt.Errorf("no ID column")
	}
	set := map[string]bool{}
	for {
		row, e := reader.Read()
		if e == io.EOF {
			break
		}
		if e != nil || len(set) >= 100000 {
			return nil, "", fmt.Errorf("malformed or oversized CSV")
		}
		if id := strings.TrimSpace(row[col]); id != "" {
			set[id] = true
		}
	}
	if len(set) == 0 {
		return nil, "", fmt.Errorf("no IDs")
	}
	return set, strings.ToLower(strings.TrimSpace(head[col])), nil
}
func (p project) overlaps(r *review, files map[string]bool) {
	paths := []string{}
	for n := range files {
		paths = append(paths, n)
	}
	sort.Strings(paths)
	for _, file := range paths {
		if filepath.Base(file) != "train.csv" {
			continue
		}
		for _, split := range []string{"test.csv", "validation.csv", "val.csv", "holdout.csv"} {
			other := filepath.ToSlash(filepath.Join(filepath.Dir(file), split))
			if !files[other] {
				continue
			}
			a, k, e := ids(filepath.Join(p.root, file))
			b, l, err := ids(filepath.Join(p.root, other))
			if e != nil || err != nil || k != l {
				r.skipped++
				continue
			}
			r.pairs++
			n := 0
			for id := range a {
				if b[id] {
					n++
				}
			}
			if n > 0 {
				r.add(1, fmt.Sprintf("REVIEW · %q and %q share %d unique %s values", file, other, n, k), "Confirm IDs are global, then inspect the partition before training.")
			}
		}
	}
}
func (p project) reviewProject(ref string) error {
	r := review{}
	files := map[string]bool{}
	current := map[string]bool{}
	if m, e := p.manifest(); e == nil {
		bad, u := p.audit(m, false)
		for _, s := range bad {
			r.add(0, "FAILED · "+s, "Compare with the approved baseline and run verify.")
		}
		for _, s := range u {
			r.add(2, "UNVERIFIED · "+s, "Review coverage before relying on this check.")
		}
	} else {
		fmt.Println("UNVERIFIED · no usable baseline. Auditing current files only.")
	}
	if e := p.walk(func(n string) error {
		if strings.HasSuffix(n, ".py") {
			r.python(n, filepath.Join(p.root, n))
		}
		if instruction(n) {
			current[n] = true
		}
		if strings.HasSuffix(n, ".csv") {
			files[n] = true
		}
		return nil
	}); e != nil {
		return e
	}
	p.overlaps(&r, files)
	fmt.Println(p.history(ref, &r, current))
	fmt.Printf("Audit · %d Python files · %d scalar passes · %d files partially or wholly unverified · %d CSV pairs · %d skipped checks\n", r.files, r.passed, r.unknown, r.pairs, r.skipped)
	if r.total == 0 {
		fmt.Println("No findings within checked scope.")
	}
	for i, f := range r.top {
		fmt.Printf("%d. %s\n   %s\n", i+1, f.text, f.hint)
	}
	if r.total > 5 {
		fmt.Printf("%d more findings. Fix or review the top five and rerun.\n", r.total-5)
	}
	return p.showTraining("")
}
