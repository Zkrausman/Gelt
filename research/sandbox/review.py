"""Syntactic hypotheses only. Names and literals are never resolved at runtime."""
import ast
import re

HINTS = {
    "sma": ("sma", "sma_cross"), "rolling": ("sma", "sma_cross"),
    "ema": ("ema_cross", "ema_cross"), "ewm": ("ema_cross", "ema_cross"),
    "rsi": ("rsi14", "rsi14"), "atr": (None, "atr_breakout"),
    "momentum": ("momentum", None), "pct_change": ("momentum", None),
    "donchian": ("channel", "donchian_channel"), "breakout": ("breakout", None),
}
EXPOSURE = re.compile(r"(?:^|_)(shorts?|shorting|leverage[d]?|margin|futures|options?|"
                      r"derivatives?|perpetuals?|perps?|swaps?)(?:_|$)")
GRID = {"product", "ParameterGrid", "GridSearchCV", "RandomizedSearchCV"}


def name(node):
    if isinstance(node, ast.Name):
        return node.id
    if isinstance(node, ast.Attribute):
        return node.attr
    return ""


def arg(call, keys, index=0):
    for keyword in call.keywords:
        if keyword.arg in keys:
            return keyword.value
    if len(call.args) > index:
        return call.args[index]


class Review:
    def __init__(self):
        self.findings = []
        self.hints = []
        self.aliases = {}
        self.constants = {}
        self.costs = set()
        self.split = False

    def issue(self, cell, line, kind):
        finding = dict(cell=cell, line=line, kind=kind)
        if not self.findings or self.findings[-1] != finding:
            self.findings.append(finding)

    def finish(self):
        for cost in ("fee", "slippage"):
            if cost not in self.costs:
                self.issue(None, None, "missing_" + cost)
        return self.findings

    def integer(self, node):
        if isinstance(node, ast.Constant) and type(node.value) is int:
            return node.value
        if isinstance(node, ast.Name):
            return self.constants.get(node.id)
        if isinstance(node, ast.UnaryOp) and isinstance(node.op, ast.USub):
            n = self.integer(node.operand)
            return -n if n is not None else None

    def inspect(self, nodes, cell):
        split_end = None
        for node in sorted((n for n in nodes if hasattr(n, "lineno")),
                           key=lambda n: (n.lineno, n.col_offset)):
            def flag(kind):
                self.issue(cell, node.lineno, kind)

            if isinstance(node, (ast.Import, ast.ImportFrom)):
                for alias in node.names:
                    prefix = node.module + "." if isinstance(node, ast.ImportFrom) and node.module else ""
                    self.aliases[alias.asname or alias.name] = prefix + alias.name
            if isinstance(node, (ast.Assign, ast.AnnAssign)):
                targets = node.targets if isinstance(node, ast.Assign) else [node.target]
                for target in targets:
                    if (name(target).lower() in ("position", "weight", "target_weight")
                            and (self.integer(node.value) or 0) < 0):
                        flag("exposure")
                    if isinstance(target, ast.Name):
                        self.constants[target.id] = self.integer(node.value)
            ident = name(node)
            if isinstance(node, ast.keyword):
                ident = node.arg or ""
            if isinstance(node, ast.Constant) and isinstance(node.value, str) and len(node.value) < 64:
                ident = node.value
            words = set(re.findall("[a-z]+", ident.lower()))
            if EXPOSURE.search(ident.lower()):
                flag("exposure")
            if isinstance(node, ast.keyword) or isinstance(getattr(node, "ctx", None), ast.Store):
                if words & {"fee", "fees", "commission", "commissions"}:
                    self.costs.add("fee")
                if words & {"slip", "slippage"}:
                    self.costs.add("slippage")
            if isinstance(node, ast.Subscript):
                bounds = node.slice
                if isinstance(bounds, ast.Tuple):
                    bounds = bounds.elts
                else:
                    bounds = [bounds]
                for part in bounds:
                    limits = (part.lower, part.upper, part.step) if isinstance(part, ast.Slice) else [part]
                    for bound in limits:
                        if (self.integer(bound) or 0) < 0 or (
                                isinstance(bound, ast.UnaryOp) and isinstance(bound.op, ast.USub)):
                            flag("negative_index")
                        if isinstance(bound, ast.BinOp) and isinstance(bound.op, ast.Add):
                            flag("future_index")
            if isinstance(node, (ast.For, ast.AsyncFor)):
                target = name(node.target).lower()
                if (isinstance(node.iter, (ast.List, ast.Tuple, ast.Set))
                        or name(getattr(node.iter, "func", None)) in GRID
                        or any(k in target + name(node.iter).lower() for k in
                               ("param", "window", "period", "grid", "lookback", "threshold", "fast", "slow"))):
                    flag("parameter_grid")
            if not isinstance(node, ast.Call):
                continue
            receiver = node.func.value if isinstance(node.func, ast.Attribute) else None
            base = name(receiver)
            full = (self.aliases.get(base, base) + "." + node.func.attr
                    if receiver is not None else self.aliases.get(name(node.func), name(node.func)))
            fn = full.split(".")[-1]
            if fn in ("open", "exec", "eval") or full == "os.system" or full.startswith("subprocess."):
                flag("unsafe_call")
            if fn in GRID:
                flag("parameter_grid")
            # Arguments run before the split. Keep scanning them in source order.
            if split_end is not None and (node.lineno, node.col_offset) >= split_end:
                self.split = True
            if fn in ("train_test_split", "TimeSeriesSplit"):
                end = (node.end_lineno, node.end_col_offset)
                split_end = end if split_end is None else min(split_end, end)
            if not self.split and fn in ("fit", "fit_transform", "normalize", "standardize", "scale",
                                        "zscore", "mean", "std", "min", "max"):
                if not (isinstance(receiver, ast.Call) and name(receiver.func) in
                        ("rolling", "expanding", "ewm")):
                    flag("possible_full_sample_" + fn)
            if fn == "shift":
                periods = arg(node, ("periods",))
                if (self.integer(periods) or 0) < 0 or (
                        isinstance(periods, ast.UnaryOp) and isinstance(periods.op, ast.USub)):
                    flag("future_shift")
            key = fn.lower()
            if key in HINTS:
                index = 1 if len(node.args) > 1 and key not in ("rolling", "ewm", "pct_change") else 0
                window = self.integer(arg(node, ("window", "period", "timeperiod", "length",
                                                "span", "periods", "n"), index))
                if window is None or not 1 <= window <= 365:
                    continue
                if key == "rsi" and window != 14 or key == "atr" and not 7 <= window <= 72:
                    continue
                v4, v5 = HINTS[key]
                self.hints.append(dict(cell=cell, line=node.lineno, indicator=key,
                                       window=window, v4=v4, v5=v5))
        if split_end is not None:
            self.split = True  # Carry the completed split into later notebook cells.
