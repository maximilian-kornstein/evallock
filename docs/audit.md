# Audit an existing project

Run `/evallock:audit` for up to five ranked findings and suggested checks. The scanner reads the working tree, including untracked files. It never runs project code, tests or training jobs.

Git comparisons default to HEAD. Choose an earlier revision from the terminal.

```sh
sh /absolute/path/to/evallock/plugin/run.sh audit HEAD~3
```

| Check | What to look for |
|---|---|
| Baseline | Changes to protected files or [expected answers](goals.md). First use trusts existing files. |
| Git history | Changes to project instructions, removed Python tests, fewer assertions, new skips or weaker numeric thresholds. Inspect intentional refactors separately. |
| Training loops | Missing calls to `step`, `backward` or `zero_grad`, backward on detached values, or clearing gradients immediately before an update. |
| Data splits | Shared IDs between `train.csv` and nearby `test.csv`, `validation.csv`, `val.csv` or `holdout.csv` in the same directory. |
| Scalar formulas | [Known functions and gradient pairs](guide.md) checked with Python. |

CSV checks compare trimmed `sample_id` or `id` values, count unique matches and hide row contents. Confirm IDs are global. Each file can contain up to 100,000 distinct IDs and 8 MiB.

Git gets ten seconds and a 12 MiB tree listing. Check skipped counts. The audit is advisory. For a blocking decision use [verify](guide.md) or a [reviewed policy](goals.md).
