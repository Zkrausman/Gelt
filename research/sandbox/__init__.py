"""Bounded offline AST review of inert Python and notebook sources."""
import ast
import io
import json
import os
from pathlib import Path
import re
import stat
import tokenize
import warnings

from research.datalake import lake

MAX_FILE = 256 * 1024
MAX_TOTAL = 2 * 1024 * 1024
MAX_ENTRIES = 512
MAX_CELLS = 256
MAX_NODES = 100_000


def sources(root):
    """Walk by pinned directory descriptors. Never follow target links."""
    flags = os.O_RDONLY | os.O_NOFOLLOW | os.O_CLOEXEC
    entries = total = 0

    def walk(fd, prefix, depth):
        nonlocal entries, total
        if depth > 12:
            raise ValueError("directory depth limit")
        names = []
        with os.scandir(fd) as stream:
            for entry in stream:
                entries += 1
                if entries > MAX_ENTRIES:
                    raise ValueError("entry limit")
                names.append(entry.name)
        for name in sorted(names):
            path = prefix + name
            info = os.stat(name, dir_fd=fd, follow_symlinks=False)
            if stat.S_ISDIR(info.st_mode):
                child = os.open(name, flags | os.O_DIRECTORY, dir_fd=fd)
                try:
                    yield from walk(child, path + "/", depth + 1)
                finally:
                    os.close(child)
            elif not stat.S_ISREG(info.st_mode) or info.st_nlink != 1:
                raise ValueError("links and special files forbidden")
            elif name.endswith((".py", ".ipynb")):
                with os.fdopen(os.open(name, flags | os.O_NONBLOCK, dir_fd=fd), "rb") as src:
                    actual = os.fstat(src.fileno())
                    if (not stat.S_ISREG(actual.st_mode) or actual.st_nlink != 1
                            or not os.path.samestat(info, actual)):
                        raise ValueError("source changed")
                    raw = src.read(MAX_FILE + 1)
                total += len(raw)
                if len(raw) > MAX_FILE or total > MAX_TOTAL:
                    raise ValueError("source byte limit")
                yield path, raw

    fd = os.open(root.anchor, flags | os.O_DIRECTORY)
    try:
        for part in root.parts[1:]:
            new = os.open(part, flags | os.O_DIRECTORY, dir_fd=fd)
            os.close(fd)
            fd = new
        yield from walk(fd, "", 0)
    finally:
        os.close(fd)


def unique(pairs):
    obj = dict(pairs)
    if len(obj) != len(pairs):
        raise ValueError("duplicate notebook key")
    return obj


def cells(path, raw):
    text = raw.decode("utf-8-sig")
    if path.endswith(".py"):
        yield None, text
        return
    notebook = json.loads(text, object_pairs_hook=unique)
    items = notebook.get("cells") if isinstance(notebook, dict) else None
    if not isinstance(items, list) or len(items) > MAX_CELLS:
        raise ValueError("invalid notebook cells")
    for index, cell in enumerate(items, 1):
        if not isinstance(cell, dict) or cell.get("cell_type") not in ("code", "raw", "markdown"):
            raise ValueError("invalid notebook cell")
        if cell["cell_type"] != "code":
            continue
        source = cell.get("source")
        if isinstance(source, list) and all(isinstance(line, str) for line in source):
            source = "".join(source)
        if not isinstance(source, str):
            raise ValueError("invalid notebook source")
        yield index, source


def parse(text):
    # Count tokens before AST construction, including continuations and unary chains.
    depth = width = 0
    for token in tokenize.generate_tokens(io.StringIO(text).readline):
        if token.type == tokenize.NEWLINE:
            width = 0
        if token.type == tokenize.OP:
            depth += (token.string in "([{") - (token.string in ")]}")
        width += 1
        if depth > 64 or width > 512:
            raise ValueError("expression limit")
    with warnings.catch_warnings():
        warnings.simplefilter("ignore")  # Never echo target source in warnings.
        return ast.parse(text)


def analyze(root, trace_sha256, as_of):
    from .review import Review

    if not re.fullmatch("[a-f0-9]{64}", trace_sha256):
        raise ValueError("expected exact trace SHA-256")
    if not re.fullmatch(r"[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z", as_of):
        raise ValueError("expected UTC seconds with Z")
    lake.parse(as_of)
    root = Path(root).absolute()
    if ".." in root.parts:
        raise ValueError("ambiguous root")
    files = []
    remaining = MAX_NODES
    complete = True
    for path, raw in sources(root):
        review = Review()
        count = 0
        try:
            for cell, text in cells(path, raw):
                count += 1
                try:
                    tree = parse(text)
                except (SyntaxError, tokenize.TokenError, ValueError, RecursionError, OverflowError):
                    review.issue(cell, None, "unparsed_source")
                    complete = False
                    continue
                nodes = list(ast.walk(tree))
                remaining -= len(nodes)
                if remaining < 0:
                    raise OverflowError("AST node limit")
                review.inspect(nodes, cell)
        except (ValueError, RecursionError):
            review.issue(None, None, "invalid_document")
            complete = False
        files.append(dict(path=path, sha256=lake.digest(raw), code_units=count,
                          findings=review.finish(), hints=review.hints))
    if not any(file["code_units"] for file in files):
        complete = False
    return dict(schema="gelt.sandbox.review.v1", trace_sha256=trace_sha256,
                as_of=as_of, complete=complete, files=files, evidence="static_hypotheses_only")
