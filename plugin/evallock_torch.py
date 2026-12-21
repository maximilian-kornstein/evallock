"""Optional PyTorch training probe. Only imported by the user's training script."""
import json
import math
import os
from pathlib import Path
import secrets
import sys
import tempfile
import time

import torch


class TrainingAlert(RuntimeError):
    """Opt-in early exit. The caller is responsible for checkpointing."""


class TrainingGuard:
    """Call check after optimizer.step and before clearing gradients."""

    def __init__(self, model, optimizer, *, expected=None, every=25, warmup=5,
                 min_steps_per_second=None, total_steps=None, budget_seconds=None,
                 stop=False, report=".evallock/run.json"):
        if type(every) is not int or every < 1 or type(warmup) is not int or warmup < 1:
            raise ValueError("every and warmup must be positive integers")
        if total_steps is not None and (type(total_steps) is not int or total_steps < 1):
            raise ValueError("total_steps must be a positive integer")
        for x in (min_steps_per_second, budget_seconds):
            if x is not None and (not math.isfinite(x) or x <= 0):
                raise ValueError("timing limits must be positive and finite")
        if budget_seconds is not None and total_steps is None:
            raise ValueError("budget_seconds requires total_steps")
        self.every, self.warmup, self.stop = every, warmup, stop
        self.minimum, self.total, self.budget = min_steps_per_second, total_steps, budget_seconds
        self.report = Path(report) if report is not None else None
        self.run = secrets.token_hex(8)
        self.optimizer = optimizer
        self.step = self.samples = self.slow = self.last = 0
        self.rate = self.projected = None
        self.done = False
        self.issues = []
        self.previous, self.stalled = {}, {}
        self.params = {}
        self.start = self.last_time = time.monotonic()
        named = dict(model.named_parameters())
        if expected is None:
            candidates = [n for n, p in named.items() if p.requires_grad]
            # Bound memory and device synchronization. Spread probes across layers.
            expected = [candidates[i*(len(candidates)-1)//max(1, min(8, len(candidates))-1)]
                        for i in range(min(8, len(candidates)))]
        if isinstance(expected, str):
            expected = [expected]
        self.explicit = list(dict.fromkeys(expected))
        self._save("UNVERIFIED")
        print(f"EvalLock · training run {self.run}", file=sys.stderr)
        if not self.explicit:
            self._alert("no trainable parameters selected")
        members = self._members()
        for name in self.explicit:
            p = named.get(name)
            if p is None or not p.requires_grad:
                self._alert(f"{name}: missing or frozen")
            elif id(p) not in members:
                self._alert(f"{name}: absent from optimizer")
            elif not p.numel() or p.layout != torch.strided or not p.is_contiguous():
                self._alert(f"{name}: unsupported parameter layout")
            else:
                self.params[name] = p
                self.previous[name] = self._sample(p)
                self.stalled[name] = 0
        self._save("UNVERIFIED")
        self.start = self.last_time = time.monotonic()

    def _members(self):
        return {id(p) for g in self.optimizer.param_groups for p in g["params"]}

    @staticmethod
    def _sample(p):
        v = p.detach().view(-1)
        return v[::max(1, (v.numel()+255)//256)].clone()

    def _save(self, state):
        if self.report is None:
            return
        data = dict(version=1, run=self.run, state="REVIEW" if self.issues else state,
                    step=self.step, checks=self.samples, monitored=len(self.params),
                    steps_per_second=self.rate, projected_seconds=self.projected,
                    updated=int(time.time()), issues=self.issues[:8])
        if self.report.parent.is_symlink():
            raise ValueError("training report directory must not be a symlink")
        self.report.parent.mkdir(parents=True, exist_ok=True)
        fd, path = tempfile.mkstemp(dir=self.report.parent)
        try:
            with os.fdopen(fd, "w", encoding="utf8") as f:
                json.dump(data, f, allow_nan=False)
            os.replace(path, self.report)
        finally:
            Path(path).unlink(missing_ok=True)

    def _alert(self, reason):
        if reason not in self.issues:
            self.issues.append(reason)
            print(f"EvalLock · REVIEW step {self.step} · {reason}", file=sys.stderr)
            self._save("REVIEW")
        if self.stop:
            raise TrainingAlert(reason)

    def check(self, loss):
        """One call per optimizer update. Never pass a microbatch count."""
        if self.done:
            raise RuntimeError("training guard already finished")
        self.step += 1
        if (self.step > self.warmup and (self.step-self.warmup) % self.every
                and self.step != self.total and not (self.budget and time.monotonic()-self.start > self.budget and not self.issues)):
            self.pending = loss.detach() if torch.is_tensor(loss) else loss
            return
        self._observe(loss)

    def _observe(self, loss):
        self.samples += 1
        if not math.isfinite(float(loss.detach() if torch.is_tensor(loss) else loss)):
            self._alert("nonfinite loss")
        members = self._members()
        for name, p in self.params.items():
            if not p.requires_grad or id(p) not in members:
                self._alert(f"{name}: frozen or removed from optimizer")
            g = p.grad
            current = self._sample(p)
            if not torch.isfinite(current).all().item():
                self._alert(f"{name}: nonfinite weights")
            if g is None:
                reason = "missing gradient"
            elif g.layout != torch.strided or not g.is_contiguous():
                self._alert(f"{name}: unsupported gradient layout")
                continue
            elif not torch.isfinite(self._sample(g)).all().item():
                self._alert(f"{name}: nonfinite gradient")
                continue
            elif torch.equal(self.previous[name], current):
                reason = "sampled weights unchanged"
            else:
                reason = ""
            self.previous[name] = current
            self.stalled[name] = self.stalled[name]+1 if reason else 0
            if self.stalled[name] >= 3:
                self._alert(f"{name}: {reason} after three stalled checks")
        now = time.monotonic()
        if self.budget and now-self.start > self.budget:
            self._alert("elapsed training time exceeded budget")
        if self.last >= self.warmup and now > self.last_time:
            self.rate = (self.step-self.last)/(now-self.last_time)
            if self.total:
                self.projected = now-self.start + max(0, self.total-self.step)/self.rate
            slow = ((self.minimum is not None and self.rate < self.minimum) or
                    (self.budget is not None and self.projected > self.budget))
            self.slow = self.slow+1 if slow else 0
            if self.slow >= 2:
                self._alert("two consecutive windows below requested speed or over time budget")
        self.last_time, self.last = now, self.step
        self._save("RUNNING")

    def finish(self):
        """Mark the run complete only after the training loop succeeds."""
        if self.done:
            return
        if self.step != self.last:
            self._observe(self.pending)
        self.done = True
        if self.total is not None and self.step != self.total:
            self._alert(f"expected {self.total} updates, observed {self.step}")
        if self.budget and time.monotonic()-self.start > self.budget:
            self._alert("elapsed training time exceeded budget")
        enough = (self.samples >= 3 and self.last == self.step and
                  (self.minimum is None and self.budget is None or self.rate is not None))
        self._save("COMPLETE" if enough else "UNVERIFIED")
