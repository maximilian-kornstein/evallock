# EvalLock

Catch training bugs before they cost you GPU hours. EvalLock checks Python formulas, flags weakened tests and protects evaluation files in Claude Code.

Paste into Claude Code.

```text
/plugin install evallock --marketplace maximilian-kornstein/evallock
```

Start a new session at the project root. Run `/evallock:audit` to find issues, `/evallock:guard` to review protection and `/evallock:verify` to recheck results.

Python enables numerical checks. Live monitoring uses the optional `evallock_torch.py` helper. Windows requires Git Bash. Analytics is off by default.

[Copy a prompt for your agent](https://github.com/maximilian-kornstein/evallock/blob/main/docs/prompts.md)
