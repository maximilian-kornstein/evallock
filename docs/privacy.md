# Privacy

**Analytics is off by default.** Local state includes project paths, fingerprints, results and notices. Numerical findings can include sample values.

The optional PyTorch probe saves timing, counts, a random run ID and warnings in `.evallock/run.json`. Warnings can include parameter names. The collector never receives this file. Ignore `.evallock/` in Git and delete reports separately.

## Opt in or out

Review your collector’s policy first. Set `EL` to the path to `plugin/run.sh`. Opt-in requires Python 3 and terminal confirmation.

```sh
sh "$EL" analytics on https://YOUR-HOST/usage
```

SessionStart sends a random 128-bit installation ID until one successful check-in per UTC month. The receiving network sees your IP. Code, prompts, paths and research results stay local.

```sh
sh "$EL" analytics off
```

Opting out deletes local consent and the ID. Server records remain. The example collector stores keyed hashes and last active months until the operator deletes them. Reinstalls can create new IDs. Unauthenticated check-ins can be fabricated. Counts represent participating IDs.

## Host a collector

Generate a secret once. Save it securely and reuse it across restarts to avoid duplicate counts.

```sh
export EVALLOCK_SECRET="$(python3 -c 'import secrets; print(secrets.token_hex(32))')"
python3 analytics/server.py
```

Visit http://127.0.0.1:8765 for the dashboard or `/stats` for totals. SQLite uses `~/.evallock-usage.db`. Setting `EVALLOCK_REPO=owner/repo` enables direct GitHub requests from dashboard visitors for stars and asset downloads.

Keep the single-worker server on loopback behind a TLS proxy with rate limits, size limits, timeouts and access logs disabled. Publish your retention and contact policy first.
