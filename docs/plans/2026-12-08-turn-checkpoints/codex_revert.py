"""Prove Codex app-server's thread/revert drops a turn and every later turn.

usage: codex_revert.py <codex binary> <empty git dir> [revert|control]
"""
import json
import queue
import subprocess
import sys
import threading

codex, cwd, mode = sys.argv[1], sys.argv[2], (sys.argv[3] if len(sys.argv) > 3 else "revert")
p = subprocess.Popen([codex, "app-server"], cwd=cwd, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                     stderr=subprocess.DEVNULL, text=True)
inbox: "queue.Queue[dict]" = queue.Queue()


def reader():
    for line in p.stdout:
        try:
            inbox.put(json.loads(line))
        except ValueError:
            pass


threading.Thread(target=reader, daemon=True).start()
next_id = [0]


def call(method, params, timeout=60):
    next_id[0] += 1
    rid = next_id[0]
    p.stdin.write(json.dumps({"jsonrpc": "2.0", "id": rid, "method": method, "params": params}) + "\n")
    p.stdin.flush()
    while True:
        msg = inbox.get(timeout=timeout)
        if msg.get("id") == rid and "method" not in msg:
            if "error" in msg:
                raise SystemExit(f"{method} failed: {msg['error']}")
            return msg["result"]


def turn(thread_id, text, timeout=240):
    res = call("turn/start", {"threadId": thread_id, "input": [{"type": "text", "text": text}],
                              "approvalPolicy": "never"})
    turn_id = res["turn"]["id"]
    reply = []
    while True:
        msg = inbox.get(timeout=timeout)
        m = msg.get("method")
        if m == "item/completed" and msg["params"]["item"].get("type") == "agentMessage":
            reply.append(msg["params"]["item"].get("text", ""))
        if m == "turn/completed" and msg["params"]["turn"]["id"] == turn_id:
            return turn_id, "".join(reply).strip()


call("initialize", {"clientInfo": {"name": "spike", "title": None, "version": "0"}})
p.stdin.write(json.dumps({"jsonrpc": "2.0", "method": "initialized"}) + "\n")
p.stdin.flush()
thread = call("thread/start", {"cwd": cwd, "approvalPolicy": "never", "sandbox": "read-only"})["thread"]
tid = thread["id"]
t1, _ = turn(tid, "Remember the codeword ALPHA. Reply with only OK.")
t2, _ = turn(tid, "Remember the codeword BETA. Reply with only OK.")
print(f"thread={tid} turn1={t1} turn2={t2}")
if mode == "revert":
    res = call("thread/revert", {"threadId": tid, "beforeTurnId": t2})
    print("revert ok; thread id after revert:", res["thread"]["id"])
_, answer = turn(tid, "List every codeword I gave you in this conversation, comma-separated, nothing else.")
print(f"[{mode}] answer: {answer}")
p.kill()
