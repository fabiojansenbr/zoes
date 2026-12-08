"""Prove Pi's RPC `fork` at a user message drops that message and every later turn.

usage: pi_fork.py <cwd> <session dir> [fork|control]
"""
import json
import queue
import subprocess
import sys
import threading

cwd, sessions, mode = sys.argv[1], sys.argv[2], (sys.argv[3] if len(sys.argv) > 3 else "fork")
p = subprocess.Popen(["pi", "--mode", "rpc", "--provider", "fake", "--model", "fake-1", "--session-dir", sessions], cwd=cwd, stdin=subprocess.PIPE,
                     stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True)
inbox: "queue.Queue[dict]" = queue.Queue()


def reader():
    for line in p.stdout:
        try:
            inbox.put(json.loads(line))
        except ValueError:
            pass


threading.Thread(target=reader, daemon=True).start()
n = [0]


def command(obj, timeout=60):
    n[0] += 1
    rid = f"r{n[0]}"
    p.stdin.write(json.dumps({"id": rid, **obj}) + "\n")
    p.stdin.flush()
    while True:
        msg = inbox.get(timeout=timeout)
        if msg.get("type") == "response" and msg.get("id") == rid:
            if not msg.get("success"):
                raise SystemExit(f"{obj['type']} failed: {msg}")
            return msg.get("data")


def prompt(text, timeout=240):
    command({"type": "prompt", "message": text})
    reply = []
    while True:
        msg = inbox.get(timeout=timeout)
        t = msg.get("type")
        if t == "message_end" and msg.get("message", {}).get("role") == "assistant":
            for part in msg["message"].get("content", []):
                if part.get("type") == "text":
                    reply.append(part["text"])
        if t == "agent_end":
            return "".join(reply).strip()


prompt("Remember the codeword ALPHA. Reply with only OK.")
prompt("Remember the codeword BETA. Reply with only OK.")
forks = command({"type": "get_fork_messages"})["messages"]
print("fork points:", [(m["entryId"], m["text"][:30]) for m in forks])
if mode == "fork":
    beta = next(m for m in forks if "BETA" in m["text"])
    data = command({"type": "fork", "entryId": beta["entryId"]})
    print("fork returned prompt text:", data.get("text", "")[:60], "| cancelled:", data.get("cancelled"))
answer = prompt("List every codeword I gave you in this conversation, comma-separated, nothing else.")
print(f"[{mode}] answer: {answer}")
p.kill()
