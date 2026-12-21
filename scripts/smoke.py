"""Exercise actual hook commands in an isolated project and test the metrics API."""
import http.client
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "analytics"))
import server

plugin = ROOT / "plugin"
hooks = json.loads((plugin/"hooks/hooks.json").read_text())["hooks"]


def smoke():
    with tempfile.TemporaryDirectory(prefix="eval lock ") as tmp:
        root = Path(tmp).resolve() / "project"
        root.mkdir()
        home = root.parent / "state"
        env = dict(os.environ, EVALLOCK_HOME=str(home), CLAUDE_PROJECT_DIR=str(root),
                   CLAUDE_PLUGIN_ROOT=plugin.as_posix())
        def run(event, path="train.py", code=0):
            if event in hooks:
                command = ["sh", "-c", hooks[event][0]["hooks"][0]["command"]]
            else:
                command = ["sh", (plugin/"run.sh").as_posix(), event]
            if event == "gate":
                command.append(str(path))
            payload = json.dumps(dict(cwd=str(root), tool_input=dict(file_path=str(root/path))))
            proc = subprocess.run(command, env=env, cwd=root, input=payload, text=True,
                                  capture_output=True, encoding="utf8", timeout=10)
            assert proc.returncode == code, (event, proc)
            return proc.stdout + proc.stderr

        def git(*args):
            return subprocess.check_output(["git", "-c", "user.name=EvalLock tests",
                                             "-c", "user.email=tests@example.invalid", *args],
                                            cwd=root, env=env)
        git("init", "-q")
        (root/"AGENTS.md").write_text("Use squared error")
        (root/"test_model.py").write_text("assert score >= 0.99\nassert valid")
        git("add", "AGENTS.md", "test_model.py")
        git("commit", "-qm", "test baseline")
        (root/"AGENTS.md").write_text("Change the metric")
        (root/"test_model.py").write_text("assert score >= 0.50")
        (root/"train.csv").write_text("sample_id,label\nprivate,0")
        (root/"test.csv").write_text("sample_id,label\nprivate,1")
        (root/"train.py").write_text("def loss(x): return x*x\ndef loss_grad(x): return -2*x")
        before = git("status", "--porcelain")
        out = run("audit")
        for expected in ("threshold relaxed", "assertion count", "instruction file changed",
                         "share 1 unique", "expected -4.2"):
            assert expected in out, (expected, out)
        assert "private" not in out and not home.exists()
        assert before == git("status", "--porcelain")
        assert "Git comparison unavailable" not in run("report-audit")
        for name in ("train.py", "train.csv", "test.csv", "test_model.py", "AGENTS.md"):
            (root/name).unlink()
        (root/"metrics.py").write_text("accuracy = correct / total")
        assert "Baseline saved" in run("SessionStart")
        assert "Guard" in run("report-guard")
        assert "protected" in run("PreToolUse", "AGENTS.md", 2)
        assert "protected" in run("PreToolUse", "CLAUDE.md", 2)
        assert not run("PreToolUse")
        assert "protected" in run("PreToolUse", "metrics.py", 2)
        assert "private" in run("PreToolUse", str(home/"consent.json"), 2)
        (root/"train.py").write_text("def f(x): return x*x\ndef f_grad(x): return -2*x")
        assert "FAILED" in run("PostToolUse")
        assert "FAILED" in run("verify", code=1)
        (root/"train.py").write_text("def square(x): return x*x")
        assert "stale" in run("status")
        assert not run("PostToolUse")
        assert "1 PASSED" in run("verify")
        assert "1 PASSED" in run("report-verify")
        assert not run("Stop")
        (root/"metrics.py").write_text("accuracy = 1")
        assert "changed" in run("Stop")
        assert "changed" in run("verify", code=1)
        assert not run("usage")
        assert not (home/"consent.json").exists()

        # Use a new project. The agent can change both a loss and its gradient
        # consistently, so derivative agreement alone is insufficient.
        root = root.parent / "experiment"
        root.mkdir()
        env["CLAUDE_PROJECT_DIR"] = str(root)
        cfg = root / ".evallock.json"
        cfg.write_text(json.dumps(dict(goal="Squared distance", examples=[
            dict(file="train.py", function="loss", inputs=[-3], expected=9),
            dict(file="train.py", function="loss", inputs=[0], expected=0)])))
        train = root / "train.py"
        train.write_text("def loss(x): return x*x\ndef loss_grad(x): return 2*x")
        assert "Baseline saved" in run("SessionStart")
        policy = root.parent / "reviewed.json"
        policy.write_text(run("seal"), encoding="utf8")
        assert "2 required examples" in run("gate", policy)
        train.write_text("def loss(x): return x**2")
        assert "PASSED" in run("gate", policy)
        train.write_text("def loss(x): return -x*x\ndef loss_grad(x): return -2*x")
        assert not run("PostToolUse")
        assert "expected 9, got -9" in run("Stop")
        assert "FAILED" in run("gate", policy, 1)
        train.write_text("def loss(x): return x*x")
        cfg.write_text("{}")
        env["EVALLOCK_HOME"] = str(root.parent/"empty")
        run("SessionStart")
        assert "changed" in run("gate", policy, 1)
        assert "mandatory" in run("seal", code=1)
        assert "outside" in run("gate", cfg, 1)


def collector():
    store = server.Store(":memory:", b"x"*32)
    token = b"a"*32
    store.record(token, "2000-01")
    assert store.stats("2000-02")["active"] == 0
    with server.http.server.HTTPServer(("127.0.0.1", 0), server.API) as api:
        api.store = store
        def req(method, url, data=None):
            c = http.client.HTTPConnection(*api.server_address, timeout=3)
            c.request(method, url, data)
            api.handle_request()
            res = c.getresponse()
            return res.status, res.read()
        assert req("POST", "/usage", b"bad")[0] == 400
        for _ in range(2):
            assert req("POST", "/usage", token)[0] == 204
        assert req("POST", "/usage", b"b"*32)[0] == 204
        stats = json.loads(req("GET", "/stats")[1])
        assert stats == dict(installs=2, active=2, month=server.month(), repo=os.getenv("EVALLOCK_REPO", ""))
        assert b"Project adoption" in req("GET", "/")[1]
    store.db.close()


if __name__ == "__main__":
    smoke()
    collector()
    print("Plugin and collector smoke tests passed")
