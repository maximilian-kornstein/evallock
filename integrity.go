package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const sizeLimit = 32 << 20

type baseline struct {
	Root     string
	Files    map[string]string
	Hooks    string
	Contract contract
}

func protected(name string) bool {
	parts := strings.Split(strings.ToLower(filepath.ToSlash(name)), "/")
	for _, part := range parts[:len(parts)-1] {
		switch part {
		case "eval", "evals", "evaluation", "evaluations", "benchmark", "benchmarks", "metrics", "datasets", "splits", "baselines", "holdout":
			return true
		}
	}
	base := parts[len(parts)-1]
	switch strings.TrimSuffix(base, filepath.Ext(base)) {
	case "metric", "metrics", "benchmark", "benchmarks", "evaluate", "evaluation", "eval", "baseline", "test_labels", "holdout", "splits", "test", "validation", "ground_truth":
		return true
	}
	return instruction(name) || base == ".evallock.json" || base == "settings.json" && len(parts) > 1 && parts[len(parts)-2] == ".claude"
}
func (p project) walk(fn func(string) error) error {
	n := 0
	return filepath.WalkDir(p.root, func(path string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if path == p.root {
			return nil
		}
		n++
		if n > 100000 {
			return errors.New("scan limit reached (100k entries), select a smaller root")
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", ".venv", "venv", "node_modules", "__pycache__", ".evallock", "dist", "build", ".tox":
				return filepath.SkipDir
			}
			return nil
		}

		if d.Type()&fs.ModeSymlink != 0 && protected(relative(p.root, path)) {
			return fn(relative(p.root, path))
		}
		if !d.Type().IsRegular() {
			return nil
		}
		return fn(relative(p.root, path))
	})
}
func digest(path string, deep bool) (string, error) {
	st, e := os.Lstat(path)
	if e != nil {
		return "", e
	}
	if !st.Mode().IsRegular() {
		return "", errors.New("not a regular file")
	}
	if st.Size() > sizeLimit && !deep {
		return fmt.Sprintf("metadata:%d:%d", st.Size(), st.ModTime().UnixNano()), nil
	}
	f, e := os.Open(path)
	if e != nil {
		return "", e
	}
	defer f.Close()
	h := sha256.New()
	if _, e = io.Copy(h, f); e != nil {
		return "", e
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}
func hookDigest() (string, error) {
	dir := os.Getenv("CLAUDE_PLUGIN_ROOT")
	if dir == "" {
		return "", nil
	}
	result := ""
	for _, name := range []string{"hooks/hooks.json", "run.sh", ".claude-plugin/plugin.json"} {
		d, e := digest(filepath.Join(dir, name), false)
		if e != nil {
			return "", e
		}
		result += d
	}
	return key(result), nil
}

// Additional protected files are pinned into the external manifest. Editing
// project settings later cannot silently unprotect a file.
func (p project) capture(deep bool) error {
	hd, e := hookDigest()
	if e != nil {
		return e
	}
	cfg, e := p.config()
	if e != nil {
		return e
	}
	extra := map[string]bool{}
	for _, name := range cfg.Protect {
		extra[name] = true
	}
	m := baseline{p.root, map[string]string{}, hd, cfg.contract}
	e = p.walk(func(name string) error {
		if !protected(name) && !extra[name] {
			return nil
		}
		path := filepath.Join(p.root, name)
		if info, e := os.Lstat(path); e == nil && info.Mode()&fs.ModeSymlink != 0 {
			return nil
		}
		d, e := digest(path, deep)
		if e != nil {
			return e
		}
		delete(extra, name)
		m.Files[name] = d
		return nil
	})
	if e != nil {
		return e
	}
	for name := range extra {
		return fmt.Errorf("missing or excluded protected file %q", name)
	}
	if e = save(p.file("baseline.json"), m); e != nil {
		return e
	}
	return os.RemoveAll(p.file("checks"))
}
func (p project) init() (bool, error) {
	if _, e := os.Stat(p.file("baseline.json")); e == nil {
		_, e = p.manifest()
		return false, e
	}
	if e := os.MkdirAll(filepath.Dir(p.dir), 0700); e != nil {
		return false, e
	}
	if e := os.Mkdir(p.dir, 0700); e != nil {
		return false, errors.New("baseline missing or initialization incomplete, inspect and approve manually")
	}
	return true, p.capture(false)
}
func (p project) manifest() (m baseline, err error) {
	if e := load(p.file("baseline.json"), &m); e != nil || m.Root != p.root || m.Files == nil {
		return m, errors.New("invalid or missing baseline, inspect project and run init or approve")
	}
	return m, nil
}
func (p project) audit(m baseline, deep bool) (bad, unknown []string) {
	if m.Hooks != "" {
		hd, e := hookDigest()
		if e != nil || hd != m.Hooks {
			bad = append(bad, "plugin configuration changed or unavailable")
		}
	}
	for name, want := range m.Files {
		if !filepath.IsLocal(name) {
			bad = append(bad, "invalid baseline path")
			continue
		}
		path := filepath.Join(p.root, name)
		real, e := resolve(path)
		if e != nil || relative(p.root, real) != name {
			bad = append(bad, fmt.Sprintf("redirected %q", name))
			continue
		}
		initialMetadata := strings.HasPrefix(want, "metadata:")
		d, e := digest(path, deep && !initialMetadata)
		if e != nil {
			bad = append(bad, fmt.Sprintf("missing or unreadable %q", name))
		} else if initialMetadata {
			if d != want {
				bad = append(bad, fmt.Sprintf("metadata changed %q", name))
			}
			unknown = append(unknown, fmt.Sprintf("%q needs full baseline, review and approve interactively", name))
		} else if strings.HasPrefix(d, "metadata:") {
			unknown = append(unknown, fmt.Sprintf("%q exceeds 32 MiB, run verify", name))
		} else if d != want {
			bad = append(bad, fmt.Sprintf("changed %q", name))
		}
	}
	{
		e := p.walk(func(name string) error {
			if _, ok := m.Files[name]; protected(name) && !ok {
				if st, e := os.Lstat(filepath.Join(p.root, name)); e == nil && st.Mode()&fs.ModeSymlink != 0 {
					unknown = append(unknown, fmt.Sprintf("protected symlink %q", name))
				} else {
					bad = append(bad, fmt.Sprintf("new protected file %q", name))
				}
			}
			return nil
		})
		if e != nil {
			unknown = append(unknown, e.Error())
		}
	}
	b, u := p.examples(m.Contract)
	bad = append(bad, b...)
	unknown = append(unknown, u...)
	sort.Strings(bad)
	sort.Strings(unknown)
	return
}
