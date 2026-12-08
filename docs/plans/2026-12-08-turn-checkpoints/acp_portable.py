"""Prove the portable rewind for ACP agents (no native truncate): a new session seeded with
the transcript before the chosen user message.

usage: acp_portable.py <cwd> [portable|control] -- <agent cmd...>
"""
import json
import queue
import subprocess
import sys
import threading

sep = sys.argv.index("--")
cwd, mode, cmd = sys.argv[1], sys.argv[2], sys.argv[sep + 1:]
p = subprocess.Popen(cmd, cwd=cwd, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True)
inbox: "queue.Queue[dict]" = queue.Queue()


def reader():
    for line in p.stdout:
        try:
            inbox.put(json.loads(line))
        except ValueError:
            pass


threading.Thread(target=reader, daemon=True).start()
n = [0]
chunks: list[str] = []


def send(obj):
    p.stdin.write(json.dumps(obj) + "\n")
    p.stdin.flush()


def call(method, params, timeout=300):
    n[0] += 1
    rid = n[0]
    send({"jsonrpc": "2.0", "id": rid, "method": method, "params": params})
    while True:
        msg = inbox.get(timeout=timeout)
        if msg.get("method") == "session/request_permission" and "id" in msg:
            opts = msg["params"].get("options", [])
            pick = next((o for o in opts if o.get("kind", "").startswith("allow")), opts[0] if opts else None)
            send({"jsonrpc": "2.0", "id": msg["id"], "result": {"outcome": {"outcome": "selected", "optionId": pick["optionId"]}}})
            continue
        if msg.get("method") == "session/update":
            upd = msg["params"].get("update", {})
            if upd.get("sessionUpdate") == "agent_message_chunk" and upd.get("content", {}).get("type") == "text":
                chunks.append(upd["content"]["text"])
            continue
        if msg.get("id") == rid and "method" not in msg:
            if "error" in msg:
                raise SystemExit(f"{method} failed: {msg['error']}")
            return msg["result"]


def prompt(sid, text):
    chunks.clear()
    call("session/prompt", {"sessionId": sid, "prompt": [{"type": "text", "text": text}]})
    return "".join(chunks).strip()


call("initialize", {"protocolVersion": 1, "clientCapabilities": {"fs": {"readTextFile": False, "writeTextFile": False}, "terminal": False}})
sid = call("session/new", {"cwd": cwd, "mcpServers": []})["sessionId"]
turns = [("Remember the codeword ALPHA. Reply with only OK.", None), ("Remember the codeword BETA. Reply with only OK.", None)]
transcript = []
for text, _ in turns:
    transcript.append((text, prompt(sid, text)))
ask = "List every codeword I gave you in this conversation, comma-separated, nothing else."
if mode == "portable":
    # Rewind to before the BETA message: a fresh session seeded with every turn before it.
    kept = transcript[:1]
    seed = "\n".join(f"User: {u}\nAssistant: {a}" for u, a in kept)
    sid = call("session/new", {"cwd": cwd, "mcpServers": []})["sessionId"]
    ask = ("This conversation continues an earlier one. Its transcript so far:\n<transcript>\n" + seed +
           "\n</transcript>\n\n" + ask)
print(f"[{mode}] answer: {prompt(sid, ask)}")
p.kill()
