"""Offline parity check for Gelt's specific alert and exporter formats."""
from pathlib import Path
import re
import sys

HERE = Path(__file__).resolve().parent
RULES = HERE / "alert_rules.yml"
EXPORTER = HERE.parents[1] / "internal/metrics/exporter.go"

# Keep free text closed to unreviewed endpoints and credentials, including
# unprefixed opaque values. Review new operator copy before adding it here.
SUMMARIES = {
    "GeltScrapeUnavailable": "Gelt scrape unavailable. Verify target discovery and publication.",
    "GeltTier3LockMissing": "Gelt lock signal missing or invalid. Halt escalation and notify the owner.",
    "GeltFeedGap": "Feed gap detected. Inspect completed bars before trusting decisions.",
    "GeltBarLag": "Hourly bar overdue. Verify publication time and source freshness.",
    "GeltBookEquityNonpositive": "Nonpositive book equity. Reconcile balances and marks.",
    "GeltBookDrawdown": "Book drawdown at least ten percent. Review peak and current marks.",
    "GeltLifecycleChurn": "Frequent transitions. Inspect lifecycle receipts for oscillation.",
    "GeltNotifyFailures": "Delivery failure. Check the notification channel independently.",
    "GeltCircuitOpen": "Circuit breaker open. Preserve the halt and investigate the triggering event.",
}

# Preserve interpreted strings when removing comments and raw string decoys.
GO_TOKEN = re.compile(r'''"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'|`[^`]*`|//[^\n]*|/\*[\s\S]*?\*/''')
METRIC = r"gelt_[a-z0-9_]+"
SELECTOR = METRIC + r'\{job="gelt"\}'
EXPRESSION = re.compile(
    r'up\{job="gelt"\} == 0 or absent\(up\{job="gelt"\}\)'
    rf'|\(up\{{job="gelt"\}} == 1\) unless on \(job, instance\) \({SELECTOR} == 1\)'
    rf'|(?:{SELECTOR}|increase\({SELECTOR}\[[1-9][0-9]*m\]\)) (?:==|>=|<=|>) [0-9]+'
)


def emitted(source):
    """Read literal sample writes in Publish, never HELP/TYPE or tests."""
    code = GO_TOKEN.sub(lambda m: m[0] if m[0][0] == '"' else ' ', source)
    start = 'func (e *Exporter) Publish(s Snapshot) error {'
    if code.count(start) != 1:
        raise ValueError("unsupported exporter")
    body, end, _ = code.split(start)[1].partition('\n}')
    _, builder, rendering = body.partition('var out strings.Builder')
    publication = 'e.mu.Lock()\n\te.body = out.String()\n\te.mu.Unlock()\n\treturn nil'
    if not end or not builder or not rendering.endswith(publication):
        raise ValueError("unsupported publication")
    # An unfamiliar branch could hide a write in unreachable code. Accept
    # only the exporter's current rendering constructs after builder creation.
    statements = {
        '', 'header := func(name, kind, help string) {',
        r'fmt.Fprintf(&out, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, kind)',
        'for i, f := range feeds {', 'if f != nil {',
        'for slot, b := range books {', 'if b != nil {',
        'if s.CircuitBreakerOpen {', '} else {', '}',
    }
    names = set()
    for line in rendering.removesuffix(publication).splitlines():
        line = line.strip()
        if line in statements or re.fullmatch(
                rf'header\("{METRIC}", "(?:counter|gauge)", "[^"]+"\)', line):
            continue
        sample = re.fullmatch(
            rf'fmt.Fprintf\(&out, "({METRIC})(?:\{{feed=%q\}}|\{{book=\\"%02d\\"\}})? %[dgs]\\n", [A-Za-z0-9., \[\]]+\)'
            rf'|out.WriteString\("({METRIC}) [01]\\n(?:# EOF\\n)?"\)', line)
        if not sample:
            raise ValueError("unsupported sample write")
        names.add(sample[1] or sample[2])
    if not names:
        raise ValueError("no emitted samples")
    return names


def verify(yaml, source):
    names = emitted(source)
    lines = yaml.split('\n')
    if lines[-1] == '':
        lines.pop()
    if lines[:3] != ['groups:', '  - name: gelt-offline-example', '    rules:']:
        raise ValueError("unsupported group")
    index = 3

    def require(pattern, category):
        nonlocal index
        match = re.fullmatch(pattern, lines[index]) if index < len(lines) else None
        if not match:
            raise ValueError(f"line {index + 1}: invalid or unsupported {category}")
        index += 1
        return match

    seen, referenced = set(), set()
    while index < len(lines):
        alert = require(r'      - alert: ([A-Za-z0-9]+)', 'alert')[1]
        if alert not in SUMMARIES or alert in seen:
            raise ValueError(f"line {index}: unapproved or duplicate alert")
        seen.add(alert)
        expr = require(r'        expr: (.+)', 'expression')[1]
        if not EXPRESSION.fullmatch(expr):
            raise ValueError(f"line {index}: unsupported expression")
        metrics = set(re.findall(METRIC, expr))
        if metrics - names:
            raise ValueError(f"line {index}: metric missing from exporter")
        referenced.update(metrics)
        if index < len(lines) and lines[index].startswith('        for:'):
            require(r'        for: [1-9][0-9]*m', 'duration')
        require(r'        labels: \{severity: (critical|warning)\}', 'severity')
        require('        annotations:', 'annotations')
        require(re.escape(f'          summary: "{SUMMARIES[alert]}"'), 'summary')
    if seen != SUMMARIES.keys():
        raise ValueError("incomplete rule set")
    return f"OK: {len(seen)} alerts, {len(referenced)} referenced Gelt metrics, {len(names)} emitted"


def main():
    try:
        print(verify(RULES.read_text(encoding='utf-8'), EXPORTER.read_text(encoding='utf-8')))
    except (OSError, UnicodeError):
        print("ERROR: cannot read alert or exporter input", file=sys.stderr)
        return 1
    except ValueError as exc:
        print(f"ERROR: {exc}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
