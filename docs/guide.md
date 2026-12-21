# Setup and protection

Use Claude Code 2.1.295+ in a local session. In Desktop, manage installed plugins under **Plugins → Manage plugins**. Windows requires Git Bash. Python 3.9+ enables numerical checks. The edit guard runs without Python or PyTorch.

Follow the [install steps](../README.md). For a project-only install, use the [agent prompt](prompts.md). User scope applies to all local projects.

For an extracted release, replace the path below with the marketplace folder. For paths with spaces use the [quoted terminal command](build.md).

```text
/plugin install evallock --marketplace /absolute/path/to/evallock
```

Open the project root in a fresh session. Run `/evallock:guard` and compare the first baseline with a trusted commit. Each checkout or worktree gets its own baseline. Check `/hooks` for active hooks.

## What happens automatically

| When | EvalLock action |
|---|---|
| Session starts | Record protected files, hook definitions, launcher and plugin manifest on first use. |
| Before Edit, Write, MultiEdit or NotebookEdit | Block protected paths, resolved targets, private state and plugin files. A broken baseline blocks these tools until repaired. |
| After a Python edit | Check the file in the background, cache by content hash and show the first finding. |
| Turn ends | Check for changed, missing, redirected or new protected files. Run [pinned examples](goals.md). Suppress repeated notices. |

Normal hooks make no model calls. Slash commands use Claude to display reports. Alerts can arrive a turn later.

## Protected paths

- **Directories** — `eval`, `evals`, `evaluation`, `evaluations`, `benchmark`, `benchmarks`, `metrics`, `datasets`, `splits`, `baselines`, `holdout`.
- **Filenames before the extension** — `metric`, `metrics`, `benchmark`, `benchmarks`, `evaluate`, `evaluation`, `eval`, `baseline`, `test_labels`, `holdout`, `splits`, `test`, `validation`, `ground_truth`.
- **Project rules** — `AGENTS.md`, `CLAUDE.md`, Markdown under `.claude/rules`, `.claude/settings.json` and `.evallock.json`. Direct edits to `.evallock/run.json` are also blocked.

Names match regardless of case. Add existing regular files in `.evallock.json` before first use or approve the change afterward.

```json
{"protect":["data/private.csv","src/scoring.py"]}
```

Discovery skips symlinks and `.git`, `.venv`, `venv`, `node_modules`, `__pycache__`, `.evallock`, `dist`, `build` and `.tox`. Scans stop above 100,000 entries. SessionStart and Stop have 15-second timeouts.

Automatic SHA-256 checks cover files up to 32 MiB each. Larger files start with size and modification time only. Review them, approve a full baseline, then run `verify`.

## Read the report

| Result | Meaning |
|---|---|
| PASSED | Fingerprints or sampled answers matched. |
| FAILED | A file changed or a numerical check disagreed. |
| REVIEW | A pattern needs inspection. |
| UNVERIFIED | A check was unavailable, stale, incomplete or unsupported. Counts include unchecked files and unsupported functions. |

The scanner recognizes NumPy, PyTorch, JAX and TensorFlow imports. It uses isolated Python from PATH to interpret simple top-level formulas in files up to 256 KiB. It never imports project code.

Recognized names include `sigmoid`, `relu`, `softplus`, `tanh`, `square`, `squared_error` and `absolute_error`. Same-file gradient pairs work too.

```python
def energy(x): return x*x
def energy_grad(x): return 2*x
```

A central difference checks the gradient at six inputs with step 1e-5, relative tolerance 1e-5 and absolute tolerance 1e-7. Each process gets two seconds. A consistently wrong pair can pass. Add [independent answers](goals.md) when correctness matters.

## Terminal controls

Run from the project root for direct reports.

```sh
EL=/absolute/path/to/evallock/plugin/run.sh
sh "$EL" status
sh "$EL" verify
```

`verify` exits nonzero for integrity failures, incomplete fingerprint checks and numerical mismatches. Warnings, uncovered Python and empty protection sets can still exit zero.

**Upgrade or repair** — Review the diff and plugin changes first. Run `sh "$EL" approve --interactive` to replace all fingerprints and clear cached checks. Run `verify` again.

**Uninstall** — Run `sh "$EL" analytics off`, then `sh "$EL" forget --interactive` in each project you want to clear. Use `/plugin uninstall evallock@evallock` and optionally `/plugin marketplace remove evallock`. State lives in `~/.evallock` unless you set an absolute `EVALLOCK_HOME`.

## Trust boundary

Shell writes, other tools, hard links and concurrent changes can bypass hooks. Audits can detect persistent changes but cannot undo them. Anyone with the same permissions can disable hooks or change local evidence. For final acceptance use [isolated CI](goals.md), trusted tools and read-only inputs.
