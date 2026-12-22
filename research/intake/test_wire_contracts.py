"""Compare intake validation with fresh, offline Go registries."""
import copy
from decimal import Decimal, ROUND_HALF_EVEN
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


CORPUS = json.loads(Path("testdata/wire_contracts.json").read_bytes())

# The streaming compiler deliberately clears Config. Preserve it here so we
# can verify the accepted schema and the absence of executable rejected rules.
PROBE = """package main

import (
    "encoding/json"
    "io"
    "os"

    "gelt/pkg/rules"
)

func main() {
    raw, err := io.ReadAll(os.Stdin)
    if err != nil { panic(err) }
    if err := json.NewEncoder(os.Stdout).Encode(new(rules.Registry).Compile(raw)); err != nil {
        panic(err)
    }
}
"""


class WireContracts(unittest.TestCase):
    def test_half_even_contrast(self):
        rows = [row for row in CORPUS["wire_decimals"] if "half_even" in row]
        self.assertEqual(len(rows), 2)
        for row in rows:
            unit = Decimal(1).scaleb(-row["scale"])
            rounded = Decimal(row["input"]).quantize(unit, rounding=ROUND_HALF_EVEN)
            self.assertEqual(str(rounded), row["half_even"])
            self.assertNotEqual(str(rounded), row["expected"])

    def test_handoff(self):
        self.assertEqual(CORPUS["base"], json.loads(Path("pkg/rules/testdata/btc-native.json").read_bytes()))
        self.assertEqual(len(CORPUS["handoff"]), 9)
        with tempfile.TemporaryDirectory() as tmp:
            probe = Path(tmp) / "probe.go"
            probe.write_text(PROBE)
            exe = Path(tmp) / "probe"
            subprocess.run(["go", "build", "-p", "2", "-o", exe, probe], check=True)
            for row in CORPUS["handoff"]:
                with self.subTest(row=row):
                    envelope = copy.deepcopy(CORPUS["base"])
                    packet = envelope["packet"]
                    packet.update(row.get("set", {}))
                    if "drop" in row:
                        *parts, key = row["drop"].split(".")
                        for part in parts:
                            packet = packet[part]
                        del packet[key]
                    raw = json.dumps(envelope).encode()
                    emission = subprocess.run(
                        [sys.executable, "-I", "-S", "-B", "research/intake/emit.py"],
                        input=raw, capture_output=True)
                    self.assertEqual(emission.returncode == 0, row["emit"], emission.stderr)
                    inputs = [raw]
                    if row["emit"]:
                        self.assertEqual(json.loads(emission.stdout), envelope)
                        inputs.append(emission.stdout)
                    else:
                        self.assertEqual(emission.stdout, b"")
                    for data in inputs:
                        receipt = json.loads(subprocess.check_output([exe], input=data))
                        for field in ("status", "reason", "sha256"):
                            self.assertEqual(receipt.get(field, ""), row.get(field, ""))
                        if row["status"] == "ACCEPTED":
                            self.assertEqual(receipt["config"]["schema"], "crypto-rules/v1")
                        else:
                            self.assertNotIn("config", receipt)
