"""Interpret a narrow subset of scalar formulas. Never import the project."""
import ast
import json
import math
import operator
import sys

OPS = {ast.Add: operator.add, ast.Sub: operator.sub,
       ast.Mult: operator.mul, ast.Div: operator.truediv, ast.Pow: operator.pow}
FUNCS = {"sin": math.sin, "cos": math.cos, "log": math.log, "exp": math.exp,
         "tanh": math.tanh, "sqrt": math.sqrt, "abs": abs, "max": max, "min": min}
POINTS = (-2.1, -0.7, 0.23, 0.79, 1.63, 3.5)
REFS = {"sigmoid": lambda x: 1 / (1 + math.exp(-x)),
        "relu": lambda x: max(x, 0), "softplus": lambda x: math.log1p(math.exp(x)),
        "tanh": math.tanh, "square": lambda x: x*x,
        "squared_error": lambda x, y: (x-y)**2,
        "absolute_error": lambda x, y: abs(x-y)}


def scalar(node, env):
    if isinstance(node, ast.Constant) and type(node.value) in (int, float):
        return float(node.value)
    if isinstance(node, ast.Name):
        return env[node.id]
    if isinstance(node, ast.UnaryOp) and isinstance(node.op, (ast.USub, ast.UAdd)):
        return (-1 if isinstance(node.op, ast.USub) else 1) * scalar(node.operand, env)
    if isinstance(node, ast.BinOp):
        return float(OPS[type(node.op)](scalar(node.left, env), scalar(node.right, env)))
    if isinstance(node, ast.Call) and not node.keywords:
        f = node.func
        if isinstance(f, ast.Name):
            name = f.id
        elif isinstance(f, ast.Attribute) and isinstance(f.value, ast.Name) and f.value.id in ("math", "np", "torch", "jnp"):
            name = f.attr
        else:
            raise ValueError()
        return FUNCS[name](*(scalar(arg, env) for arg in node.args))
    raise ValueError()


def invoke(fn, *values):
    args = fn.args
    if (len(args.args) != len(values) or args.vararg or args.kwarg or args.posonlyargs
            or args.kwonlyargs or fn.decorator_list):
        raise ValueError()
    env = {arg.arg: val for arg, val in zip(args.args, values)}
    for stmt in fn.body:
        if isinstance(stmt, ast.Return):
            return scalar(stmt.value, env)
        if isinstance(stmt, ast.Expr) and isinstance(stmt.value, ast.Constant):
            continue
        if isinstance(stmt, ast.Assign) and len(stmt.targets) == 1 and isinstance(stmt.targets[0], ast.Name):
            env[stmt.targets[0].id] = scalar(stmt.value, env)
        else:
            raise ValueError()
    raise ValueError()


def analyze(src):
    try:
        tree = ast.parse(src)
    except (SyntaxError, ValueError, RecursionError):
        return {"unknown": 1, "findings": ["REVIEW · Python parsing failed"]}
    functions = unique_functions(tree)
    count = sum(isinstance(n, (ast.FunctionDef, ast.AsyncFunctionDef)) for n in ast.walk(tree))
    passed, failed, findings = 0, 0, []
    for name, fn in functions.items():
        if name in REFS:
            reference = REFS[name]
        elif name.endswith("_grad") and name[:-5] in functions:
            base = functions[name[:-5]]

            def reference(x):
                h = 1e-5
                return (invoke(base, x+h) - invoke(base, x-h)) / (2*h)
        else:
            continue
        try:
            for x in POINTS:
                values = (x, x*x - 0.13) if name in ("squared_error", "absolute_error") else (x,)
                want = reference(*values)
                got = invoke(fn, *values)
                if not math.isfinite(want):
                    raise ValueError()
                if not math.isclose(got, want, rel_tol=1e-5, abs_tol=1e-7):
                    findings.append(f"FAILED · line {fn.lineno} {name} at {values} expected {want:.6g}, got {got:.6g}")
                    failed += 1
                    break
            else:
                passed += 1
        except (ValueError, TypeError, KeyError, ArithmeticError, RecursionError):
            continue
    return dict(passed=passed, failed=failed, unknown=count-passed-failed, findings=findings)


def unique_functions(tree):
    # Conservative binding check in one pass, including conditional redefinitions.
    names = set()
    ambiguous = set()
    for n in ast.walk(tree):
        if isinstance(n, (ast.FunctionDef, ast.AsyncFunctionDef, ast.ClassDef)):
            if n.name in names:
                ambiguous.add(n.name)
            names.add(n.name)
        elif isinstance(n, ast.Name) and isinstance(n.ctx, (ast.Store, ast.Del)):
            ambiguous.add(n.id)
        elif isinstance(n, ast.alias):
            if n.name == "*":
                return {}
            ambiguous.add(n.asname or n.name.split(".")[0])
    return {n.name: n for n in tree.body
            if isinstance(n, ast.FunctionDef) and n.name not in ambiguous}


def examples(src, cases):
    """Only evaluate explicit top-level formulas, never execute module code."""
    try:
        tree = ast.parse(src)
    except (SyntaxError, ValueError, RecursionError):
        return ["unknown"] * len(cases)
    functions = unique_functions(tree)
    results = []
    for case in cases:
        name = case["function"]
        if name not in functions:
            results.append("unknown")
            continue
        try:
            got = invoke(functions[name], *map(float, case["inputs"]))
            expected = case["expected"]
            if math.isclose(got, expected, rel_tol=1e-8, abs_tol=1e-10):
                results.append("pass")
            else:
                results.append(f"expected {expected:.12g}, got {got:.12g}")
        except (ValueError, TypeError, KeyError, ArithmeticError, RecursionError):
            results.append("unknown")
    return results


if __name__ == "__main__":
    if sys.argv[1:] == ["examples"]:
        cases = json.loads(sys.stdin.buffer.readline())
        print(json.dumps(examples(sys.stdin.buffer.read(), cases)))
    else:
        print(json.dumps(analyze(sys.stdin.buffer.read())))
