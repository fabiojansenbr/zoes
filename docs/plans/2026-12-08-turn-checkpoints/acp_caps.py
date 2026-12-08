"""Ask an ACP agent for its capabilities (initialize only, no model call).

usage: acp_caps.py <cwd> <cmd> [args...]
"""
import json
import subprocess
import sys
import threading

cwd, cmd = sys.argv[1], sys.argv[2:]
p = subprocess.Popen(cmd, cwd=cwd, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True)


def send(obj):
    p.stdin.write(json.dumps(obj) + "\n")
    p.stdin.flush()


def read_response(want_id, timeout=60):
    out = {}

    def run():
        for line in p.stdout:
            try:
                msg = json.loads(line)
            except ValueError:
                continue
            if msg.get("id") == want_id and ("result" in msg or "error" in msg):
                out["msg"] = msg
                return

    t = threading.Thread(target=run, daemon=True)
    t.start()
    t.join(timeout)
    return out.get("msg")


send({"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {
    "protocolVersion": 1,
    "clientCapabilities": {"fs": {"readTextFile": False, "writeTextFile": False}, "terminal": False},
    "clientInfo": {"name": "spike", "version": "0"},
}})
r = read_response(1)
if r is None:
    print("no initialize response")
else:
    res = r.get("result", r.get("error"))
    print(json.dumps({"agentInfo": res.get("agentInfo"), "agentCapabilities": res.get("agentCapabilities")}, indent=1))
p.kill()
