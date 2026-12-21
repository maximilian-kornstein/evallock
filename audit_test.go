package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInstructionProtection(t *testing.T) {
	for _, n := range []string{"CLAUDE.md", "src/AGENTS.md", ".claude/rules/style.md"} {
		if !protected(n) {
			t.Errorf("missed %s", n)
		}
	}
	if protected("docs/intro.md") {
		t.Fatal("blocked normal documentation")
	}
}
func TestWeakenedChecks(t *testing.T) {
	cases := []struct {
		old, new string
		want     int
	}{
		{"assert acc > .9", "assert acc > .9", 0},
		{"assert acc >= 0.98", "assert acc >= 0.90", 1},
		{"assert error < 0.1", "assert error < 0.2", 1},
		{"assert error < 0.1", "assert error < 0.01", 0},
		{"assert a\nassert b", "assert a", 1},
		{"assert x", "@pytest.mark.skip\nassert x", 1},
		{"'''\nassert a\n'''", "", 0},
	}
	for _, c := range cases {
		var r review
		r.diff("tests/x.py", []byte(c.old), []byte(c.new))
		if r.total != c.want {
			t.Errorf("%+v got %+v", c, r)
		}
	}
}
func TestIDOverlap(t *testing.T) {
	p := fixture(t)
	write(t, p, "train.csv", "sample_id,label\nprivate1,1\nprivate2,0\n")
	write(t, p, "test.csv", "sample_id,label\nprivate1,0\nprivate1,1\n")
	r := review{}
	files := map[string]bool{"train.csv": true, "test.csv": true}
	p.overlaps(&r, files)
	if r.pairs != 1 || r.total != 1 || strings.Contains(r.top[0].text, "private") || !strings.Contains(r.top[0].text, "1 unique") {
		t.Fatal(r)
	}
	write(t, p, "test.csv", "sample_id,label\nprivate3,1")
	r = review{}
	p.overlaps(&r, files)
	if r.total != 0 || r.pairs != 1 {
		t.Fatal(r)
	}
}
func TestStrings(t *testing.T) {
	var res result
	static([]byte("x = 'loss.detach()'\n\"\"\"\nassert True\n\"\"\"\n# assert True\nx = '#' + y.detach()"), &res)
	if len(res.Findings) != 1 || !strings.Contains(res.Findings[0], "line 6") {
		t.Fatal(res)
	}
}
func TestTrainingState(t *testing.T) {
	p := fixture(t)
	id := "01456789abcdef00"
	if p.showTraining(id) == nil {
		t.Fatal("missing report accepted")
	}
	data := trainingReport{Version: 1, Run: id, Step: 10, Checks: 4, Monitored: 1, State: "COMPLETE", Updated: time.Now().Unix()}
	for _, state := range []string{"COMPLETE", "RUNNING", "UNVERIFIED", "REVIEW", "bogus"} {
		data.State = state
		if e := save(filepath.Join(p.root, ".evallock", "run.json"), data); e != nil {
			t.Fatal(e)
		}
		if (p.showTraining(id) == nil) != (state == "COMPLETE") {
			t.Fatal(state)
		}
		if p.showTraining("another") == nil {
			t.Fatal("wrong run accepted")
		}
	}
}
func TestLoopWarnings(t *testing.T) {
	for _, c := range []struct {
		src  string
		warn bool
	}{
		{"loss.backward\noptimizer.step()", true},
		{"opt.step  # forgot invocation", true},
		{"loss.detach().backward()", true},
		{"loss.backward()\nopt.zero_grad()\nopt.step()", true},
		{"opt.zero_grad()\nloss.backward()\nopt.step()", false},
		{"callback = opt.step", false},
		{"loss.backward()\nother.zero_grad()\nopt.step()", false},
		{"print('opt.step')", false},
	} {
		got := loopWarnings(codeOnly([]byte(c.src)))
		if (len(got) > 0) != c.warn {
			t.Fatalf("%q: %v", c.src, got)
		}
	}
}
