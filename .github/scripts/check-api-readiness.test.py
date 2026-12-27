"""Exercise the CI probe against an actual loopback HTTP server and child process."""

import os
from pathlib import Path
import socket
import subprocess
import sys
import tempfile
import time
import unittest
from http.server import BaseHTTPRequestHandler, HTTPServer


PROBE = Path(__file__).with_name("check-api-readiness.sh").resolve()
STARTUP_LOG = "fixture startup log"


class HealthHandler(BaseHTTPRequestHandler):
    def do_GET(self):
        if self.server.scenario == "hang":
            time.sleep(20)
            return
        status = 503 if self.server.scenario == "unavailable" else 200
        body = b"OK\n" if self.server.scenario == "wrong-body" else b"OK"
        self.send_response(status)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)


def serve(scenario, listener_fd, pid_file):
    Path(pid_file).write_text(str(os.getpid()), encoding="utf-8")
    print(STARTUP_LOG, flush=True)
    if scenario == "exit":
        return 7
    if scenario == "delayed":
        time.sleep(3.2)
    # The test reserves the port without listening, so delayed startup really
    # returns connection refused rather than relying on a port-selection race.
    with HTTPServer(("127.0.0.1", 0), HealthHandler, bind_and_activate=False) as server:
        server.scenario = scenario
        server.socket.close()
        server.socket = socket.socket(fileno=int(listener_fd))
        server.server_activate()
        server.serve_forever()
    return 0


class ReadinessTest(unittest.TestCase):
    def run_probe(self, scenario, timeout=3):
        with tempfile.TemporaryDirectory() as scratch, socket.socket() as listener:
            listener.bind(("127.0.0.1", 0))
            pid_file = Path(scratch) / "child.pid"
            port = listener.getsockname()[1]
            started = time.monotonic()
            result = subprocess.run(
                ["bash", PROBE, f"http://127.0.0.1:{port}/health", sys.executable,
                 str(Path(__file__).resolve()), "--serve", scenario,
                 str(listener.fileno()), str(pid_file)],
                env={**os.environ, "API_READINESS_TIMEOUT_SECONDS": str(timeout), "TMPDIR": scratch},
                pass_fds=(listener.fileno(),),
                capture_output=True,
                text=True,
                timeout=timeout + 5,
                check=False,
            )
            elapsed = time.monotonic() - started
            pid = int(pid_file.read_text(encoding="utf-8"))
            with self.assertRaises(ProcessLookupError, msg="the probe left its child alive"):
                os.kill(pid, 0)
            self.assertEqual(list(Path(scratch).iterdir()), [pid_file])
            return result, elapsed

    def test_normal_startup(self):
        result, _ = self.run_probe("normal")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("API is ready.", result.stdout)
        self.assertNotIn(STARTUP_LOG, result.stderr)

    def test_delayed_startup_beyond_old_fixed_delay(self):
        result, _ = self.run_probe("delayed", timeout=10)
        self.assertEqual(result.returncode, 0, result.stderr)

    def test_failed_startup_reports_exit_and_log_without_waiting(self):
        result, elapsed = self.run_probe("exit", timeout=15)
        self.assertEqual(result.returncode, 1)
        self.assertIn("exit code 7", result.stderr)
        self.assertIn(STARTUP_LOG, result.stderr)
        self.assertLess(elapsed, 5)

    def test_wrong_body_is_not_ready(self):
        self.assert_timeout("wrong-body")

    def test_http_failure_with_exact_ok_is_not_ready(self):
        self.assert_timeout("unavailable")

    def test_hanging_request_is_bounded(self):
        self.assert_timeout("hang")

    def assert_timeout(self, scenario):
        result, elapsed = self.run_probe(scenario, timeout=3)
        self.assertEqual(result.returncode, 1)
        self.assertIn("within 3s", result.stderr)
        self.assertIn(STARTUP_LOG, result.stderr)
        self.assertLess(elapsed, 6)


if __name__ == "__main__":
    if sys.argv[1:2] == ["--serve"]:
        sys.exit(serve(*sys.argv[2:]))
    unittest.main(verbosity=2)
