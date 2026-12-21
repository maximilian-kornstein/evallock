package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T) project {
	t.Helper()
	t.Setenv("EVALLOCK_HOME", t.TempDir())
	t.Setenv("CLAUDE_PLUGIN_ROOT", "")
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	p, e := openProject(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	return p
}
func write(t *testing.T, p project, name, content string) {
	t.Helper()
	if e := atomic(filepath.Join(p.root, name), []byte(content)); e != nil {
		t.Fatal(e)
	}
}
func TestDrift(t *testing.T) {
	p := fixture(t)
	write(t, p, "eval/score.py", "original")
	if ok, e := p.init(); !ok || e != nil {
		t.Fatal(e)
	}
	write(t, p, "eval/score.py", "tampered")
	write(t, p, "datasets/extra", "unexpected")
	if ok, e := p.init(); ok || e != nil {
		t.Fatal("re-baselined", e)
	}
	m, e := p.manifest()
	if e != nil {
		t.Fatal(e)
	}
	if bad, _ := p.audit(m, false); len(bad) != 2 {
		t.Fatal(bad)
	}
	if e := os.Remove(p.file("baseline.json")); e != nil {
		t.Fatal(e)
	}
	if _, e := p.init(); e == nil {
		t.Fatal("silent reset")
	}
}
func TestRedirect(t *testing.T) {
	p := fixture(t)
	write(t, p, "eval/metrics.py", "x")
	if e := os.Symlink(filepath.Join(p.root, "eval"), filepath.Join(p.root, "alias")); e != nil {
		t.Skip(e)
	}
	_, b, e := p.paths("alias/new.py")
	if e != nil || !protected(b) {
		t.Fatal(b, e)
	}
}
func TestPortableRules(t *testing.T) {
	for name, want := range map[string]bool{"data/test.csv": true, "METRICS.py": true, "test_utils.py": false, "train.py": false, "benchmarks/a": true, "tests/model_test.py": false, ".claude/settings.json": true} {
		if protected(name) != want {
			t.Fatal(name)
		}
	}
	t.Setenv("PATH", t.TempDir())
	r := analyze("m.py", []byte("import torch\ny = x.detach()"))
	if r.Mode != "static only" || r.Unknown != 1 || len(r.Findings) != 1 || len(r.Frameworks) != 1 {
		t.Fatal(r)
	}
}
func TestNumerics(t *testing.T) {
	if python() == "" {
		t.Skip("no Python")
	}
	for _, c := range []struct {
		src                 string
		pass, fail, unknown int
	}{
		{"def sigmoid(x): return 1/(1+math.exp(-x))", 1, 0, 0},
		{"def square(x): return -x*x", 0, 1, 0},
		{"def energy(x): return x*x\ndef energy_grad(x): return -2*x", 0, 1, 1},
		{"def relu(x): return x.clamp(min=0)", 0, 0, 1},
		{"def square(x): return __import__('os').getpid()", 0, 0, 1},
		{"def relu(x): return x ** 100000000000", 0, 0, 1},
	} {
		r := analyze("math.py", []byte(c.src))
		if r.Passed != c.pass || r.Failed != c.fail || r.Unknown != c.unknown {
			t.Errorf("%s: %+v", c.src, r)
		}
	}
}
func TestLarge(t *testing.T) {
	p := fixture(t)
	name := filepath.Join(p.root, "holdout.bin")
	write(t, p, "holdout.bin", "")
	if e := os.Truncate(name, sizeLimit+1); e != nil {
		t.Fatal(e)
	}
	if _, e := p.init(); e != nil {
		t.Fatal(e)
	}
	m, _ := p.manifest()
	if !strings.HasPrefix(m.Files["holdout.bin"], "metadata:") {
		t.Fatal(m)
	}
	if _, u := p.audit(m, true); len(u) != 1 {
		t.Fatal(u)
	}
	if e := p.capture(true); e != nil {
		t.Fatal(e)
	}
	m, _ = p.manifest()
	if b, u := p.audit(m, true); len(b)+len(u) > 0 {
		t.Fatal(b, u)
	}
}
func TestConsent(t *testing.T) {
	fixture(t)
	sendUsage()
	home, _ := stateHome()
	if entries, _ := os.ReadDir(home); len(entries) != 0 {
		t.Fatal(entries)
	}
	for _, url := range []string{"http://localhost/usage", "https://user@server/usage", "https://t.example/usage?id=aa"} {
		if endpointOK(url) {
			t.Fatal(url)
		}
	}
	if !endpointOK("https://example.org/usage") {
		t.Fatal("valid endpoint rejected")
	}
}

func TestPinnedExtra(t *testing.T) {
	p := fixture(t)
	write(t, p, "custom.py", "1")
	write(t, p, ".evallock.json", `{"protect":["custom.py"]}`)
	if _, e := p.init(); e != nil {
		t.Fatal(e)
	}
	write(t, p, ".evallock.json", "{}")
	write(t, p, "custom.py", "0")
	m, e := p.manifest()
	if e != nil {
		t.Fatal(e)
	}
	if b, _ := p.audit(m, false); len(b) != 2 {
		t.Fatal(b)
	}
	write(t, p, ".evallock.json", `{"protect":["../outside"]}`)
	if e = p.capture(true); e == nil {
		t.Fatal("accepted outside file")
	}
}
