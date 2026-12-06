"""Offline validation of an inert Gelt-specific MCP declaration.

Reads only the adjacent checked-in example. No real environment, client
configuration, credentials, package execution, tool discovery, or network.
This is not a validator of a merged or effective runtime configuration.
"""

from pathlib import Path
import tomllib
import unittest


EXAMPLE = Path(__file__).with_name("project-readonly.toml.example")
ERROR = "invalid inert Gelt MCP configuration contract"

EXPECTED = {
    "mcp_servers": {
        "gelt_alpaca_readonly": {
            "enabled": False,
            "required": False,
            "environment_id": "local",
            "command": "uvx",
            "args": ["alpaca-mcp-server==2.4.1", "--transport", "stdio"],
            "env_vars": ["ALPACA_API_KEY", "ALPACA_SECRET_KEY"],
            "enabled_tools": ["get_option_chain", "get_option_snapshot"],
            "default_tools_approval_mode": "prompt",
            "startup_readiness": "connection",
            "supports_parallel_tool_calls": False,
            "env": {
                "ALPACA_PAPER_TRADE": "true",
                "ALPACA_TOOLSETS": "options-data",
                "DATA_API_URL": "https://data.alpaca.markets",
            },
        },
    },
}


class ContractError(ValueError):
    pass


def exact_tree(actual, expected):
    """Reject arbitrary extra keys and bool/int type confusion."""
    if type(actual) is not type(expected):
        return False
    if isinstance(expected, dict):
        return actual.keys() == expected.keys() and all(
            exact_tree(actual[key], value) for key, value in expected.items()
        )
    if isinstance(expected, list):
        return len(actual) == len(expected) and all(
            exact_tree(a, e) for a, e in zip(actual, expected)
        )
    return actual == expected


def validate_inert_contract(raw: bytes) -> None:
    """Accept only the disabled, exact-scope review declaration."""
    if type(raw) is not bytes or not raw or len(raw) > 4096:
        raise ContractError(ERROR)
    try:
        parsed = tomllib.loads(raw.decode("utf-8"))
    except (UnicodeError, ValueError, RecursionError):
        raise ContractError(ERROR) from None
    if not exact_tree(parsed, EXPECTED):
        raise ContractError(ERROR)


class ProjectContractTests(unittest.TestCase):
    def setUp(self):
        self.original = EXAMPLE.read_bytes()

    def test_checked_in_disabled_project_example(self):
        self.assertEqual(EXAMPLE.name, "project-readonly.toml.example")
        validate_inert_contract(self.original)

    def test_mutations_fail_closed(self):
        cases = {
            "enabled": (b"enabled = false", b"enabled = true"),
            "integer-as-bool": (b"enabled = false", b"enabled = 0"),
            "omitted-enable": (b"enabled = false\n", b""),
            "required": (b"required = false", b"required = true"),
            "remote-environment": (b'environment_id = "local"', b'environment_id = "remote"'),
            "unpinned-package": (b"alpaca-mcp-server==2.4.1", b"alpaca-mcp-server"),
            "different-version": (b"alpaca-mcp-server==2.4.1", b"alpaca-mcp-server==1.0.13"),
            "legacy-serve": (b'"--transport", "stdio"', b'"serve"'),
            "env-file": (b'"--transport", "stdio"', b'"--transport", "stdio", "--env-file", "synthetic.env"'),
            "network-transport": (b'"--transport", "stdio"', b'"--transport", "streamable-http"'),
            "extra-credential-forward": (
                b'"ALPACA_SECRET_KEY"]',
                b'"ALPACA_SECRET_KEY", "SYNTHETIC_OTHER"]',
            ),
            "missing-credential-forward": (
                b'"ALPACA_API_KEY", "ALPACA_SECRET_KEY"',
                b'"ALPACA_API_KEY"',
            ),
            "inline-credential": (
                b'ALPACA_PAPER_TRADE = "true"',
                b'ALPACA_API_KEY = "synthetic-inline-secret"\nALPACA_PAPER_TRADE = "true"',
            ),
            "paper-omitted": (b'ALPACA_PAPER_TRADE = "true"\n', b""),
            "paper-not-true": (b'ALPACA_PAPER_TRADE = "true"', b'ALPACA_PAPER_TRADE = "false"'),
            "paper-boolean": (b'ALPACA_PAPER_TRADE = "true"', b'ALPACA_PAPER_TRADE = true'),
            "all-default": (b'ALPACA_TOOLSETS = "options-data"\n', b""),
            "empty-toolsets": (b'ALPACA_TOOLSETS = "options-data"', b'ALPACA_TOOLSETS = ""'),
            "mixed-toolsets": (b'ALPACA_TOOLSETS = "options-data"', b'ALPACA_TOOLSETS = "options-data,trading"'),
            "different-endpoint": (b"https://data.alpaca.markets", b"https://example.invalid"),
            "missing-data-origin": (b'DATA_API_URL = "https://data.alpaca.markets"\n', b""),
            "missing-client-allowlist": (
                b'enabled_tools = ["get_option_chain", "get_option_snapshot"]\n',
                b"",
            ),
            "order-tool": (
                b'"get_option_chain", "get_option_snapshot"',
                b'"get_option_chain", "get_option_snapshot", "place_option_order"',
            ),
            "other-tool": (
                b'"get_option_chain", "get_option_snapshot"',
                b'"get_option_chain", "get_option_bars"',
            ),
            "duplicate-tool": (
                b'"get_option_chain", "get_option_snapshot"',
                b'"get_option_chain", "get_option_chain"',
            ),
            "auto-approval": (b'default_tools_approval_mode = "prompt"', b'default_tools_approval_mode = "auto"'),
            "cached-startup": (b'startup_readiness = "connection"', b'startup_readiness = "catalog"'),
            "parallel": (b"supports_parallel_tool_calls = false", b"supports_parallel_tool_calls = true"),
        }
        for name, (old, new) in cases.items():
            with self.subTest(name=name):
                self.assertIn(old, self.original)
                with self.assertRaisesRegex(ContractError, "^" + ERROR + "$"):
                    validate_inert_contract(self.original.replace(old, new, 1))

    def test_extra_sections_and_malformed_data_fail_closed(self):
        inputs = [
            b"model = 'synthetic-model'\n" + self.original,
            self.original + b"\n[mcp_servers.other]\nenabled = true\n",
            self.original + b"\nALPACA_PAPER_TRADE = 'true'\n",
            self.original + b"\n[invalid",
            self.original + b"\xff",
            b"",
            b"#" * 4097,
        ]
        for raw in inputs:
            with self.subTest(size=len(raw)):
                with self.assertRaisesRegex(ContractError, "^" + ERROR + "$"):
                    validate_inert_contract(raw)

    def test_no_execution_or_environment_evaluation(self):
        # A credential-looking value is never accepted, evaluated or echoed.
        synthetic = b"do-not-echo-synthetic-secret"
        edited = self.original + b'\nALPACA_SECRET_KEY = "' + synthetic + b'"\n'
        with self.assertRaises(ContractError) as outcome:
            validate_inert_contract(edited)
        self.assertEqual(str(outcome.exception), ERROR)


if __name__ == "__main__":
    unittest.main()
