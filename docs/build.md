# Build and release

Use Go 1.23+ and Python 3.9+. The Go build has no third-party modules.

```sh
go test ./...
go vet ./...
scripts/build.sh
python3 scripts/smoke.py
python3 bench/run.py
claude plugin validate --strict --profile directory plugin
claude plugin validate --strict .claude-plugin/marketplace.json
```

With PyTorch installed, run `python3 scripts/test_training.py`. Regenerating the demo requires Pillow and DejaVu fonts.

Build one target with `scripts/build.sh linux-amd64`. Other targets are `linux-arm64`, `darwin-amd64`, `darwin-arm64` and `windows-amd64`. Windows requires Git Bash.

## Install locally

Run from the root containing `.claude-plugin/marketplace.json`.

```sh
claude plugin install evallock --marketplace "$PWD" --scope user
```

## Publish

1. Bump the plugin version. Rebuild all targets after changing Go, `formulas.py` or `analytics/client.py`.
2. Run `sha256sum plugin/runtime/* > SHA256SUMS`. Distribute checksums through a trusted channel.
3. Include `plugin/runtime` on the marketplace repository’s default branch. Test a fresh clone. Use the public install command below.

```text
/plugin install evallock --marketplace maximilian-kornstein/evallock
```
