"""Use real CPU training and a deterministic fake clock for budget checks."""
import json
from pathlib import Path
import tempfile
import os
import subprocess
import sys
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1]/"plugin"))
import torch
from evallock_torch import TrainingGuard, TrainingAlert


class TrainingTests(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.file = Path(folder.name)/"run.json"
        self.model = torch.nn.Linear(2, 1)
        torch.nn.init.ones_(self.model.weight)
        torch.nn.init.zeros_(self.model.bias)
        self.opt = torch.optim.SGD(self.model.parameters(), lr=0.01)

    def guard(self, **kwargs):
        return TrainingGuard(self.model, self.opt, report=self.file, **kwargs)

    def train(self, g, steps=5):
        for _ in range(steps):
            self.opt.zero_grad()
            loss = self.model(torch.ones(2, 2)).square().mean()
            loss.backward()
            self.opt.step()
            g.check(loss)

    def read(self):
        return json.loads(self.file.read_text())

    def test_valid(self):
        self.model.bias.requires_grad_(False)
        g = self.guard()
        self.train(g, 10)
        g.finish()
        self.assertEqual(self.read()["state"], "COMPLETE")
        self.assertEqual(self.read()["monitored"], 1)

    def test_probe_preserves_weights(self):
        control = torch.nn.Linear(2, 1)
        control.load_state_dict(self.model.state_dict())
        opt = torch.optim.SGD(control.parameters(), lr=0.01)
        g = self.guard(total_steps=8)
        self.train(g, 8)
        g.finish()
        for _ in range(8):
            opt.zero_grad()
            control(torch.ones(2, 2)).square().mean().backward()
            opt.step()
        for left, right in zip(control.parameters(), self.model.parameters()):
            self.assertTrue(torch.equal(left, right))

    def test_end_to_end(self):
        root = self.file.parent/"project"
        root.mkdir()
        el = Path(__file__).resolve().parents[1]/"plugin"/"run.sh"
        env = dict(os.environ, EVALLOCK_HOME=str(root.parent/"state"), CLAUDE_PROJECT_DIR=str(root))
        def run(*args, code=0):
            r = subprocess.run(["sh", str(el), *args], cwd=root, env=env,
                               capture_output=True, text=True)
            self.assertEqual(r.returncode, code, (r.stdout, r.stderr))
            return r.stdout
        (root/"metrics.py").write_text("def square(x): return x*x")
        run("guard")
        self.file = root/".evallock"/"run.json"
        g = self.guard(total_steps=5)
        self.train(g)
        run("verify", "--run", g.run, code=1)
        g.finish()
        self.assertIn("COMPLETE", run("verify", "--run", g.run))
        self.assertIn(g.run, run("audit"))
        self.opt.param_groups[0]["lr"] = 0
        bad = self.guard()
        self.train(bad, 3)
        bad.finish()
        self.assertIn("unchanged", run("verify", "--run", bad.run, code=1))

    def test_elapsed_stop(self):
        with patch("evallock_torch.time.monotonic", return_value=0) as clock:
            g = self.guard(stop=True, total_steps=100, budget_seconds=10)
            clock.return_value = 11
            with self.assertRaisesRegex(TrainingAlert, "elapsed"):
                self.train(g, 1)

    def test_opt_in_stop(self):
        self.model.bias.requires_grad_(False)
        with self.assertRaisesRegex(TrainingAlert, "frozen"):
            self.guard(expected=["bias"], stop=True)
        self.assertEqual(self.read()["state"], "REVIEW")

    def test_stalled(self):
        self.opt.param_groups[0]["lr"] = 0.0
        g = self.guard()
        self.train(g, 3)
        self.assertIn("unchanged", g.issues[0])

    def test_no_gradient(self):
        g = self.guard()
        for _ in range(3):
            g.check(0)
        self.assertIn("missing gradient", g.issues[0])

    def test_nan(self):
        g = self.guard(stop=True)
        with self.assertRaisesRegex(TrainingAlert, "nonfinite loss"):
            g.check(float("nan"))

    def test_missing(self):
        self.opt = torch.optim.SGD([self.model.bias], lr=0.01)
        self.assertIn("absent", self.guard().issues[0])

    def test_budget(self):
        with patch("evallock_torch.time.monotonic", return_value=0) as clock:
            g = self.guard(warmup=1, every=1, total_steps=100, budget_seconds=200)
            for t in (1, 5, 6, 10):
                clock.return_value = t
                self.train(g, 1)
                self.assertFalse(g.issues)
            clock.return_value = 14
            self.train(g, 1)
            self.assertIn("budget", g.issues[0])
            self.assertEqual(self.read()["projected_seconds"], 394)

    def test_truncated(self):
        g = self.guard(total_steps=100)
        self.train(g, 4)
        self.assertEqual(self.read()["state"], "RUNNING")
        g.finish()
        self.assertEqual(self.read()["state"], "REVIEW")


if __name__=="__main__":
    unittest.main()
