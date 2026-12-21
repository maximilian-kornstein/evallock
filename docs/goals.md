# Pin the research goal

A loss and its gradient can agree even when both signs are wrong. Give EvalLock an independent expected answer.

Create `.evallock.json` before the first session.

```json
{
  "goal": "Minimize squared error",
  "examples": [
    {"file":"train.py","function":"loss","inputs":[-3],"expected":9},
    {"file":"train.py","function":"loss","inputs":[0],"expected":0},
    {"file":"train.py","function":"loss","inputs":[0.5],"expected":0.25}
  ]
}
```

The goal labels the check. The examples define success. Keep `train.py` editable so equivalent formulas can pass. Use [protect](guide.md) for files that must stay fixed.

The first baseline saves the examples. For an existing baseline, review the changes and run `sh "$EL" approve --interactive`. The Stop hook checks examples after each turn, including shell edits. Inspect results with `/evallock:status`.

## Independent review

1. Start in a trusted checkout. Set `EL` to an absolute path to a trusted `plugin/run.sh` outside the project. Run `sh "$EL" init` if needed. Review the baseline and fully hash large files with interactive approval.
2. Run `sh "$EL" seal > ../review-candidate.json` using a fresh filename. Check the exit code and review the policy. Put the approved copy in read-only storage outside the candidate checkout.
3. In isolated CI, use an immutable candidate snapshot as the working directory. Mount the trusted launcher, binaries, Python and policy read-only. Use a trusted PATH and unset `CLAUDE_PROJECT_DIR`. Require exit code zero.

```sh
sh "$EL" gate /trusted/reviewed.json
```

The gate uses the external policy and current files. Changed fingerprints, wrong answers, missing Python, timeouts and unsupported examples prevent a pass.

## Coverage

Use up to 128 examples with 16 numeric inputs each. Simple top-level Python formulas share a five-second budget. Files must be regular `.py` files up to 256 KiB. Tolerances are 1e-8 relative and 1e-10 absolute.

The policy is an unsigned snapshot. Protect its storage and the CI workflow. Visible examples can be hardcoded. Check the real implementation on held-out data before trusting a research result.
