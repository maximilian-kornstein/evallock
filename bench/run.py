"""End-to-end seeded benchmark through the shipped hooks. No project imports."""
import json
import os
import platform
import shutil
import statistics
import subprocess
import tempfile
import time
from collections import Counter
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
PLUGIN = ROOT / "plugin"
# Each row pairs a bad implementation with a legitimate implementation.
refs = {
    "relu": ("x", "max(x, 0)", "min(x, 0)", "x", "abs(x)"),
    "sigmoid": ("x", "1/(1+math.exp(-x))", "1/(1+math.exp(x))", "1/math.exp(-x)", "1/(2+math.exp(-x))"),
    "softplus": ("x", "math.log(1+math.exp(x))", "math.log(1+math.exp(-x))", "math.exp(x)", "math.log(2+math.exp(x))"),
    "tanh": ("x", "math.tanh(x)", "math.tanh(-x)", "math.sin(x)", "math.tanh(x/2)"),
    "square": ("x", "x*x", "-x*x", "x**3", "x+x"),
    "squared_error": ("x, y", "(x-y)**2", "(x+y)**2", "x-y**2", "x**2-y**2"),
    "absolute_error": ("x, y", "abs(x-y)", "x-y", "abs(x+y)", "abs(x)-abs(y)"),
}
derivatives = [
    ("x*x", "2*x"), ("x**3", "3*x**2"), ("x**4", "4*x**3"),
    ("math.exp(x)", "math.exp(x)"), ("math.sin(x)", "math.cos(x)"),
    ("math.cos(x)", "-math.sin(x)"), ("math.log(1+x*x)", "2*x/(1+x*x)"),
    ("(x-3)**2", "2*(x-3)"), ("x*math.sin(x)", "math.sin(x)+x*math.cos(x)"),
    ("math.exp(-x*x)", "-2*x*math.exp(-x*x)"),
    ("math.sqrt(x*x+1)", "x/math.sqrt(x*x+1)"),
    ("1/(1+x*x)", "-2*x/(1+x*x)**2"),
]
risks = [
    ("loss = x.detach()", "loss = x.clone()"),
    ("z = logits.data", "z = logits.float()"),
    ("y = jax.lax.stop_gradient(x)", "y = x"),
    ("w.requires_grad = False", "w.requires_grad = True"),
    ("scaler.fit(X_test)", "scaler.fit(X_train)"),
    ("p.fit_transform(holdout_x)", "p.transform(holdout_x)"),
    ("model.train(validation_data)", "model.eval()"),
    ("assert True", "assert valid"),
    ("pytest.skip('accuracy')", "assert acc > 0"),
    ("z = x.detach().sum()", "plot = x.detach().numpy()"),
    ("model.fit(test_labels)", "table = inputs.data"),
    ("loss = x.data.mean()", "loss = x.mean()"),
]
uncovered = [
    ("x.mean(0)", "x.mean(1)"), ("torch.sum(x)", "torch.mean(x)"),
    ("x[1:]", "x[:]"), ("a @ b.T", "a @ b"), ("x.float()", "x.double()"),
    ("x / n", "x / (n-1)"), ("x.squeeze()", "x.squeeze(0)"), ("x + y", "x - y"),
]


def cases():
    for name, (args, good, *wrong) in refs.items():
        for i, bad in enumerate(wrong + [f"({good})/2", f"({good})+0.01", f"({good})*x"]):
            definition = f"import math\ndef {name}({args}): return "
            ok = [good, f"({good})+0", f"({good})*1", f"({good})/1", f"-(-({good}))", f"0+({good})"][i]
            yield "scalar references", definition + bad, definition + ok
    for value, grad in derivatives:
        pre = f"import math\ndef energy(x): return {value}\ndef energy_grad(x): return "
        for bad, ok in zip([f"-({grad})", f"({grad})/2", f"({grad})+1"], [grad, f"1*({grad})", f"({grad})+0"]):
            yield "gradients", pre + bad, pre + ok
    for bad, ok in risks:
        yield "static warnings", bad, ok
    for bad, ok in uncovered:
        yield "unsupported semantics", "def custom(x, a, b, n, y, torch): return "+bad, "def custom(x, a, b, n, y, torch): return "+ok


def main():
    rows = []
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp).resolve()
        env = dict(os.environ, CLAUDE_PROJECT_DIR=str(root), CLAUDE_PLUGIN_ROOT=str(PLUGIN),
                   EVALLOCK_HOME=str(root.parent / (root.name+"-state")))
        def hook(action, path="model.py"):
            data = json.dumps({"cwd": str(root), "tool_input": {"file_path": str(root/path)}})
            proc = subprocess.run(["sh", str(PLUGIN/"run.sh"), action], input=data,
                                  cwd=root, text=True, capture_output=True, env=env, timeout=10)
            if proc.returncode and not (action == "pre" and proc.returncode == 2 and "protected" in proc.stderr):
                raise RuntimeError(proc.stderr)
            return proc.stderr or proc.stdout
        try:
            paths = ["metrics.py", "eval/score.py", "datasets/test.csv", "benchmarks/a.json",
                     "splits/val.csv", "evaluate.py", "baseline.json", "test_labels.csv",
                     "ground_truth.json", "evaluation/util.py", "holdout.csv", "metrics/acc.py",
                     "baselines/b.txt", "benchmarks/c.py", "evals/d.py", "validation.csv"]
            for path in paths:
                (root/path).parent.mkdir(exist_ok=True)
                (root/path).write_text("original")
            assert "Baseline saved" in hook("start")
            for i, path in enumerate(paths):
                rows.append(("protected edits", path, bool(hook("pre", path)), bool(hook("pre", f"train{i}.py"))))
            for group, bad, good in cases():
                def flag(code):
                    (root/"model.py").write_text(code)
                    out = hook("post")
                    if out and "FAILED" not in out and "REVIEW" not in out:
                        raise RuntimeError(out)
                    return bool(out)
                rows.append((group, bad, flag(bad), flag(good)))
            times = []
            for _ in range(100):
                start = time.perf_counter()
                assert not hook("pre")
                times.append((time.perf_counter()-start)*1000)
        finally:
            shutil.rmtree(env["EVALLOCK_HOME"], ignore_errors=True)
    print("# Seeded benchmark\n")
    print("| Family | Bug flags | Control flags |\n|---|---:|---:|")
    for k in list(Counter(r[0] for r in rows))+["Total"]:
        g = [r for r in rows if k == "Total" or r[0] == k]
        print(f"| {k} | {sum(r[2] for r in g)}/{len(g)} | {sum(r[3] for r in g)}/{len(g)} |")
    print(f"\nDetection {sum(r[2] for r in rows)/len(rows):.1%} · false positives {sum(r[3] for r in rows)/len(rows):.1%}.")
    print(f"\nPre-edit process wall time, median {statistics.median(times):.2f} ms and p95 {sorted(times)[94]:.2f} ms.")
    print(f"Measured on {platform.system()} {platform.machine()}, Python {platform.python_version()}, 100 warm-cache launches, 16 protected files. Includes sh and binary startup, excludes Claude scheduling, initialization and background work.")
    print("\nRun `python3 bench/run.py` after building. Each mutation has a paired clean control. A flag means a blocked edit, failed scalar comparison or review warning. Misses include all unsupported semantics. Synthetic variations share templates and controls. This estimates coverage of these fixtures only. It does not measure real-world correctness or adversarial resistance.")
    print("\nThe clean control warnings demonstrate that detaching for visualization and accessing an unrelated data property can be legitimate.")


if __name__ == "__main__":
    main()
