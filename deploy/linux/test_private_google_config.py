"""Tests only the configuration renderer, never systemd or real credentials."""
import contextlib
import io
import pathlib
import sys
import tempfile
import unittest
from unittest.mock import patch

SCRIPT = pathlib.Path(__file__).with_name("configure-private-google.sh").read_text()
CODE = compile(SCRIPT.split("<<'PY'\n", 1)[1].split("\nPY\n", 1)[0], "private-google-config", "exec")


class PrivateGoogleConfig(unittest.TestCase):
    def run_config(self, initial, inputs, mode="", secret="GOCSPX-test-secret"):
        with tempfile.TemporaryDirectory() as work:
            source, target = (pathlib.Path(work) / name for name in ("auth.env", "new.env"))
            source.write_text(initial)
            console = io.StringIO(inputs)
            # renderer uses the same TTY for input and prompts, but the test
            # separates them so prompts cannot be consumed as input.
            def fake_open(name, mode="r", *args, **kwargs):
                if name == "/dev/tty":
                    return console if mode == "r" else io.StringIO()
                raise AssertionError("Unexpected direct open")
            output = io.StringIO()
            with patch("builtins.open", fake_open), patch("getpass.getpass", return_value=secret), patch.object(sys, "argv", ["config", str(source), str(target), mode]), contextlib.redirect_stdout(output):
                exec(CODE, {})
            return target.read_text(), output.getvalue()

    def test_preserve_config_and_disable_recovery(self):
        initial = "SAAS_PUBLIC_ORIGIN=https://test.example\nSAAS_PILOT_KEY_SHA256=" + "a"*64 + "\nSAAS_WHATSAPP_KEY=unchanged\n# keep this comment\n"
        configured, output = self.run_config(initial, "owner@gmail.com\n123-client.apps.googleusercontent.com\n")
        self.assertIn("SAAS_WHATSAPP_KEY=unchanged", configured)
        self.assertIn("# keep this comment", configured)
        self.assertIn("SAAS_PILOT_GOOGLE_ONLY=0", configured)
        self.assertEqual(output.strip(), "https://test.example")
        disabled, output = self.run_config(configured, "SI\n", "--google-only")
        self.assertIn("SAAS_PILOT_GOOGLE_ONLY=1", disabled)
        self.assertEqual(disabled.count("SAAS_PILOT_GOOGLE_ONLY="), 1)
        self.assertNotIn("secret", output)

    def test_reject_invalid_email(self):
        initial = "SAAS_PUBLIC_ORIGIN=https://test.example\nSAAS_PILOT_KEY_SHA256=" + "a"*64
        with self.assertRaises(SystemExit):
            self.run_config(initial, "bad@example.com\n123-client.apps.googleusercontent.com\n")


if __name__ == "__main__":
    unittest.main()
