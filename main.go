// EvalLock's fast path never launches Python or reads dataset contents.
package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type project struct{ root, dir string }
type event struct {
	Cwd   string
	Input struct {
		Path     string `json:"file_path"`
		Notebook string `json:"notebook_path"`
	} `json:"tool_input"`
}

func key(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

func atomic(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
func save(path string, x any) error {
	b, err := json.Marshal(x)
	if err != nil {
		return err
	}
	return atomic(path, b)
}
func load(path string, x any) error {
	b, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	return json.Unmarshal(b, x)
}

func resolve(path string) (string, error) {
	a, e := filepath.Abs(path)
	if e != nil {
		return "", e
	}
	// A new file can have a symlinked parent.
	for base := a; ; base = filepath.Dir(base) {
		if _, e := os.Lstat(base); e == nil {
			real, e := filepath.EvalSymlinks(base)
			if e != nil {
				return "", e
			}
			rest, e := filepath.Rel(base, a)
			if e != nil {
				return "", e
			}
			return filepath.Join(real, rest), nil
		} else if !errors.Is(e, os.ErrNotExist) || filepath.Dir(base) == base {
			return "", e
		}
	}
}
func relative(root, path string) string {
	r, e := filepath.Rel(root, path)
	if e != nil || !filepath.IsLocal(r) {
		return ""
	}
	return filepath.ToSlash(r)
}
func stateHome() (string, error) {
	if v := os.Getenv("EVALLOCK_HOME"); filepath.IsAbs(v) {
		return v, nil
	}
	home, e := os.UserHomeDir()
	return filepath.Join(home, ".evallock"), e
}
func openProject(cwd string) (project, error) {
	if v := os.Getenv("CLAUDE_PROJECT_DIR"); v != "" {
		cwd = v
	}
	root, e := resolve(cwd)
	if e != nil {
		return project{}, e
	}
	home, e := stateHome()
	if e != nil {
		return project{}, e
	}
	return project{root, filepath.Join(home, "projects", key(root))}, nil
}
func (p project) file(s string) string { return filepath.Join(p.dir, s) }
func (p project) paths(path string) (string, string, error) {
	if path == "" {
		return "", "", errors.New("missing edit path")
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(p.root, path)
	}
	real, e := resolve(path)
	if e != nil {
		return "", "", e
	}
	return relative(p.root, path), relative(p.root, real), nil
}
func preview(items []string) []string {
	if len(items) <= 10 {
		return items
	}
	return append(items[:10:10], fmt.Sprintf("… %d more", len(items)-10))
}
func notice(s string) {
	if s != "" {
		json.NewEncoder(os.Stdout).Encode(map[string]string{"systemMessage": "EvalLock · " + s})
	}
}
func run(action string) error {
	var ev event
	hook := action == "start" || action == "pre" || action == "post" || action == "drift" || action == "usage"
	if hook {
		if e := json.NewDecoder(os.Stdin).Decode(&ev); e != nil {
			return e
		}
	}
	if action == "usage" {
		sendUsage()
		return nil
	}
	if action == "analytics" {
		return configureUsage(os.Args[2:])
	}
	p, e := openProject(ev.Cwd)
	if e != nil {
		return e
	}
	switch action {
	case "audit":
		if len(os.Args) > 3 {
			return errors.New("use audit [revision]")
		}
		ref := "HEAD"
		if len(os.Args) == 3 {
			ref = os.Args[2]
		}
		return p.reviewProject(ref)
	case "seal", "gate":
		return p.gate(action)
	case "start", "init":
		created, e := p.init()
		if e != nil {
			return e
		}
		if created {
			notice("Baseline saved. Use /evallock:status to review coverage.")
		}
		return nil
	case "pre", "post":
		path := ev.Input.Path
		if path == "" {
			path = ev.Input.Notebook
		}
		a, b, e := p.paths(path)
		if e != nil {
			return e
		}
		if action == "pre" {
			abs := path
			if !filepath.IsAbs(abs) {
				abs = filepath.Join(p.root, path)
			}
			real, e := resolve(abs)
			if e != nil {
				return e
			}
			home, _ := stateHome()
			if relative(home, real) != "" || relative(home, abs) != "" {
				return errors.New("private EvalLock state is protected")
			}
			if plugin := os.Getenv("CLAUDE_PLUGIN_ROOT"); plugin != "" && relative(plugin, real) != "" {
				return errors.New("plugin files are protected")
			}
			m, e := p.manifest()
			if e != nil {
				return e
			}
			for _, name := range []string{a, b} {
				if name == "" {
					continue
				}
				if _, ok := m.Files[name]; ok || protected(name) || name == ".evallock/run.json" {
					return fmt.Errorf("protected %q. Review changes outside Claude Code", name)
				}
			}
			return nil
		}
		if b != "" && strings.HasSuffix(b, ".py") {
			r, e := p.check(b, false)
			if e != nil {
				return e
			}
			if len(r.Findings) > 0 {
				notice(fmt.Sprintf("%q · %s", b, r.Findings[0]))
			}
		}
		return nil
	case "drift", "status", "verify", "guard":
		runID := ""
		if action == "verify" && len(os.Args) > 2 {
			if len(os.Args) != 4 || os.Args[2] != "--run" || os.Args[3] == "" {
				return errors.New("use verify [--run ID]")
			}
			runID = os.Args[3]
		}
		if action == "guard" {
			if _, e := p.init(); e != nil {
				return e
			}
			fmt.Println("Guard · direct edits to evaluation files and project instructions are protected when hooks are enabled. Check /hooks to confirm.")
			fmt.Println("Training monitoring requires the optional PyTorch probe.")
		}
		m, e := p.manifest()
		if e != nil {
			return e
		}
		issues, unknown := p.audit(m, action == "verify")
		if action == "drift" {
			msg := ""
			if len(issues) > 0 {
				msg = "FAILED · " + issues[0]
			} else if len(unknown) > 0 {
				msg = "UNVERIFIED · " + unknown[0]
			}
			var last string
			if load(p.file("last.json"), &last) != nil || msg != last {
				notice(msg)
				return save(p.file("last.json"), msg)
			}
			return nil
		}
		if action == "verify" {
			e = p.walk(func(name string) error {
				if strings.HasSuffix(name, ".py") {
					_, err := p.check(name, true)
					return err
				}
				return nil
			})
			if e != nil {
				return e
			}
		}
		fmt.Printf("EvalLock   ·   %d protected\n", len(m.Files))
		if m.Contract.Goal != "" {
			fmt.Printf("Goal  %q\n", m.Contract.Goal)
		}
		if n := len(m.Contract.Examples); n > 0 {
			fmt.Printf("%d required examples", n)
			if len(issues)+len(unknown) == 0 {
				fmt.Print(" · PASSED")
			}
			fmt.Println()
		}
		if len(m.Files) == 0 {
			fmt.Println("UNVERIFIED  no protected files found")
		} else if len(issues)+len(unknown) == 0 {
			fmt.Println("PASSED  protected fingerprints")
		}
		for _, i := range preview(issues) {
			fmt.Println("FAILED ", i)
		}
		for _, i := range preview(unknown) {
			fmt.Println("UNVERIFIED ", i)
		}
		keys := []string{}
		for k := range m.Files {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range preview(keys) {
			fmt.Printf("  %q\n", k)
		}
		if e := p.showTraining(runID); e != nil {
			return e
		}
		if action == "guard" {
			if len(issues)+len(unknown) > 0 {
				return errors.New("guard needs review")
			}
			return nil
		}
		fail, e := p.report()
		if e != nil {
			return e
		}
		if action == "verify" && (fail || len(issues) > 0 || len(unknown) > 0) {
			return errors.New("review required")
		}
		return nil
	case "approve", "forget":
		if len(os.Args) != 3 || os.Args[2] != "--interactive" {
			return errors.New("requires --interactive in a terminal")
		}
		st, e := os.Stdin.Stat()
		if e != nil || st.Mode()&os.ModeCharDevice == 0 {
			return errors.New("terminal required")
		}
		fmt.Printf("Type %s to %s the baseline and checks for %q: ", action, action, p.root)
		var reply string
		fmt.Scanln(&reply)
		if reply != action {
			return errors.New("cancelled")
		}
		if action == "forget" {
			return os.RemoveAll(p.dir)
		}
		return p.capture(true)
	default:
		return errors.New("use init | audit [revision] | guard | status | verify [--run ID] | seal | gate POLICY | approve --interactive | forget --interactive | analytics")
	}
}
func main() {
	action := ""
	if len(os.Args) > 1 {
		action = os.Args[1]
	}
	// Skill shell substitutions must return a report even on failed checks.
	skill := action == "report-verify" || action == "report-guard" || action == "report-audit"
	if skill {
		action = strings.TrimPrefix(action, "report-")
	}
	if e := run(action); e != nil {
		if skill {
			fmt.Println("Review required ·", e)
			return
		}
		msg := "UNVERIFIED · " + e.Error()
		switch action {
		case "post", "start", "drift":
			notice(msg)
			return
		case "pre":
			fmt.Fprintln(os.Stderr, "EvalLock blocked:", e)
			os.Exit(2)
		}
		fmt.Fprintln(os.Stderr, "EvalLock:", e)
		os.Exit(1)
	}
}
