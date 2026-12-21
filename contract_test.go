package main

import "testing"

func TestExamples(t *testing.T) {
	if python() == "" {
		t.Skip("no Python")
	}
	p := fixture(t)
	write(t, p, ".evallock.json", `{"goal":"product","examples":[{"file":"model.py","function":"product","inputs":[2,-3],"expected":-6}]}`)
	cfg, e := p.config()
	if e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		src          string
		bad, unknown int
	}{
		{"def product(x,y): return x*y", 0, 0},
		{"def product(x,y): return -x*y", 1, 0},
		{"def product(x,y): return x@y", 0, 1},
		{"def product(x,y): return x*y\nproduct = None", 0, 1},
		{"def product(x,y): return x*y\ndef product(x,y): return 0", 0, 1},
		{"def other(x,y): return x*y", 0, 1},
		{"def product(", 0, 1},
	} {
		write(t, p, "model.py", tc.src)
		b, u := p.examples(cfg.contract)
		if len(b) != tc.bad || len(u) != tc.unknown {
			t.Errorf("%q: %v %v", tc.src, b, u)
		}
	}
	t.Setenv("PATH", t.TempDir())
	if _, u := p.examples(cfg.contract); len(u) != 1 {
		t.Fatal("no interpreter should be unverified")
	}
}
func TestInvalidConfig(t *testing.T) {
	p := fixture(t)
	for _, v := range []string{`{"example":[]}`, `{"examples":[{"file":"../bad.py","function":"f","inputs":[],"expected":2}]}`, `{"examples":[{"file":"f.py","function":"f","inputs":[]}]}`, `{} {}`} {
		write(t, p, ".evallock.json", v)
		if _, e := p.config(); e == nil {
			t.Errorf("accepted %s", v)
		}
	}
}
