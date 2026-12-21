<img src="plugin/.claude-plugin/icon.png" alt="" width="64">

# EvalLock

Catch training bugs (SABOTAGE) before they cost you GPU hours.

EvalLock flags reversed gradients, weakened tests and overlapping sample IDs. Its Claude Code hooks block direct edits to protected benchmarks and project instructions.

## Give this to your agent

```text
Run claude plugin install evallock --marketplace maximilian-kornstein/evallock --scope local
Then run EvalLock's read-only audit at the project root. Show up to five
issues with locations and a way to check each one. Don't edit my code
or start training.
```

## Or paste this into Claude Code

```text
/plugin install evallock --marketplace maximilian-kornstein/evallock
```

Start a fresh session at the project root and run **`/evallock:audit`**.

![EvalLock catches a reversed gradient and blocks a scoring change](docs/demo.gif)

| Command | Use it to |
|---|---|
| `/evallock:guard` | Review which files EvalLock protects |
| `/evallock:verify` | Recheck formulas and files, then see the latest training report |
| `/evallock:status` | See cached results |

**Training with PyTorch?** [Give your agent a preflight checklist](docs/prompts.md) or [add the optional monitor](docs/training.md) for stalled weights, missing gradients and time overruns.

Local checks · Analytics off by default · [MIT](LICENSE)

[Setup](docs/guide.md) · [Audit](docs/audit.md) · [Research goals](docs/goals.md) · [Benchmark](docs/benchmark.md) · [Privacy](docs/privacy.md) · [Build](docs/build.md)
