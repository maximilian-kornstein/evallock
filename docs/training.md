# Catch stalled PyTorch runs

Start with `/evallock:audit`. For live checks, copy `plugin/evallock_torch.py` beside your training script. Add the guard after creating your model and optimizer.

```python
from evallock_torch import TrainingGuard

guard = TrainingGuard(model, optimizer, total_steps=1000, budget_seconds=1800)

for x, y in batches:
    optimizer.zero_grad()
    loss = criterion(model(x), y)
    loss.backward()
    optimizer.step()
    guard.check(loss)

guard.finish()
```

Set the update count and time budget for your run. Call `check` once per optimizer update before clearing gradients, including when accumulating gradients. Call `finish` only after successful completion.

**Warnings are the default.** For a single process, `stop=True` raises `TrainingAlert` on a finding. Handle checkpoints yourself. Avoid stopping one rank of a distributed job. A hung step needs a scheduler timeout.

## Tune the checks

| Setting | Behavior |
|---|---|
| `expected=["head.weight"]` | Alert if a required tensor is missing, frozen or absent from the optimizer. By default the guard samples up to eight trainable tensors. |
| `warmup=5, every=25` | Check the first five updates, then every 25 and at completion. |
| `min_steps_per_second` | Compare with a known-good run on the same hardware, precision and batch size. |
| `budget_seconds` | Estimate total wall time from the latest rate and remaining updates. Requires `total_steps`. |

Two consecutive slow or over-budget windows trigger a warning, starting at update 55 with default sampling. Elapsed budget overruns trigger separately.

The probe samples up to 256 values per selected contiguous dense tensor. Nonfinite loss, weights or gradients trigger alerts. Three stalled checks flag missing gradients or unchanged weights. Conditional branches, convergence and skipped updates can explain stalls. GPU reads synchronize at checks, so time a short pilot first.

## Review a run

`/evallock:verify` shows the latest local report. To require a specific completed run, use the ID printed at startup.

```sh
sh /absolute/path/to/evallock/plugin/run.sh verify --run YOUR_RUN_ID
```

The command fails on missing, malformed, flagged, unfinished or mismatched reports. COMPLETE means the caller reached `finish` with enough checks. Interrupted jobs may leave RUNNING reports. Fewer than three checks or missing required timing data yields UNVERIFIED.

Each run replaces `.evallock/run.json`. Use one writer per file. Set `report=None` for console only. Custom paths are separate from the default report used by Claude commands.

Reports are self-reported and independent of the current commit. Use a [separate evaluation](goals.md) for final acceptance.
