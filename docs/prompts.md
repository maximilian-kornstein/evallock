# Give this to your agent

Copy one prompt into your coding agent at the project root.

## Install and audit

```text
Install EvalLock for this project with:
claude plugin install evallock --marketplace maximilian-kornstein/evallock --scope local
Find evallock@evallock in 'claude plugin list --json'. From the project
root, run sh "<installPath>/run.sh" audit using that entry’s installPath.
Report up to five findings with evidence and the smallest check for each.
Leave project code, baselines and analytics alone. Don't start training.
```

Start a fresh Claude Code session to activate the hooks.

## Before an expensive run

```text
Run /evallock:audit. Check that the intended layers train, optimizer.step()
is called, gradients aren't cleared too early, and train and evaluation
IDs are separate. Show what the audit actually checked and what still
needs a pilot run. Don't change files or launch a job.
```

## Add PyTorch monitoring

```text
Use EvalLock’s evallock_torch.py helper in my training loop. Keep it in
warning mode. Check once after each optimizer update, before zero_grad.
Call finish only after successful completion. Preserve training settings,
seeds, checkpoints and metrics. Show the diff. Don't launch training.
```

## Review a change

```text
Run /evallock:verify and compare the current diff with my original goal.
List any changed metrics, test thresholds, data splits or project rules.
Separate measured results from assumptions. Don't approve a new baseline.
```
