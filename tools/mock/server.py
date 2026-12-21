"""Static mock of the skillmui shell, for offline layout checks.

Serves web/ with canned JSON captured from `bin/skillm.exe ... --json`, so the
frontend renders the exact same DOM as the real app without spawning processes.

The fixtures are captured from a real machine, so every path in them is scrubbed
to a placeholder before committing: the user profile is `C:/Users/you`, the repo
is `D:/skills`, tool dirs sit under `D:/tools/...`, and `%VAR%` templates stay as
templates. Re-capturing? Scrub again — `go test -run TestMockFixtures` fails on a
real user name or on this machine's data dir.
"""
import http.server
import json
import os
import socketserver
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
WEB = os.path.join(ROOT, "web")
MOCK = os.path.join(ROOT, "tools", "mock")
PORT = int(sys.argv[1]) if len(sys.argv) > 1 else 17399

MAP = {
    ("skill", "list"): "skills.json",
    ("group", "list"): "groups.json",
    ("tool", "list"): "tools.json",
    ("tool", "adapter", "list"): "adapterlist.json",
    ("tool", "discover"): "discover.json",
    ("doctor",): "doctor.json",
    ("effective",): "effective.json",
    ("matrix",): "matrix.json",
    ("repo", "info"): "repo.json",
    ("checkpoint", "list"): "cps.json",
    ("intake", "scan"): "intake.json",
}


class Handler(http.server.SimpleHTTPRequestHandler):
    def __init__(self, *a, **kw):
        super().__init__(*a, directory=WEB, **kw)

    def log_message(self, *a):
        pass

    def do_POST(self):
        if not self.path.startswith("/api/exec"):
            self.send_error(404)
            return
        n = int(self.headers.get("Content-Length") or 0)
        body = json.loads(self.rfile.read(n) or b"{}")
        argv = body.get("argv") or []
        if argv[:3] == ["tool", "adapter", "save"]:
            payload = {"ok": True, "data": {"status": "detected", "file": "mock-adapter.json"}}
        else:
            name = MAP.get(tuple(argv))
            if not name and argv[:2] == ["tool", "scan"]:
                name = "scan.json"  # 扫描带 --tool 参数，按前缀映射
            if not name and argv[:2] == ["skill", "add"]:
                name = "plan-adopt.json"  # 收编预演，路径在 argv 里，只能按前缀认
            if not name and argv[:2] == ["intake", "plan"]:
                name = "plan-adopt.json"  # 同上：纳入预演，路径在 --paths 里
            if not name:
                payload = {"ok": False, "error": {"code": "E_MOCK", "msg": "no mock for " + " ".join(argv)}}
            else:
                with open(os.path.join(MOCK, name), "rb") as f:
                    payload = json.load(f)
        data = json.dumps(payload).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)


socketserver.TCPServer.allow_reuse_address = True
with socketserver.ThreadingTCPServer(("127.0.0.1", PORT), Handler) as httpd:
    print("mock on", PORT, flush=True)
    httpd.serve_forever()
