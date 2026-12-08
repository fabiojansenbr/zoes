"""A deterministic OpenAI-compatible chat endpoint for protocol tests.

It answers "OK" to every prompt, except a prompt asking to list codewords: then it
lists the codewords (ALPHA, BETA, GAMMA...) found in the user messages the client sent.
So its answer shows exactly which history the agent replayed.

usage: fake_llm.py <port>
"""
import json
import re
import sys
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

WORDS = ["ALPHA", "BETA", "GAMMA", "DELTA"]


def text_of(content):
    if isinstance(content, str):
        return content
    return " ".join(part.get("text", "") for part in content or [] if isinstance(part, dict))


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers.get("content-length", 0))) or b"{}")
        users = [text_of(m.get("content")) for m in body.get("messages", []) if m.get("role") == "user"]
        last = users[-1] if users else ""
        if "List every codeword" in last:
            seen = [w for w in WORDS if any(re.search(rf"\b{w}\b", u) for u in users[:-1])]
            reply = ", ".join(seen) or "NONE"
        else:
            reply = "OK"
        if body.get("stream"):
            self.send_response(200)
            self.send_header("content-type", "text/event-stream")
            self.end_headers()
            base = {"id": "x", "object": "chat.completion.chunk", "created": int(time.time()), "model": body.get("model")}
            for delta, finish in (({"role": "assistant", "content": reply}, None), ({}, "stop")):
                chunk = {**base, "choices": [{"index": 0, "delta": delta, "finish_reason": finish}]}
                self.wfile.write(f"data: {json.dumps(chunk)}\n\n".encode())
            usage = {**base, "choices": [], "usage": {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}}
            self.wfile.write(f"data: {json.dumps(usage)}\n\ndata: [DONE]\n\n".encode())
            return
        out = {"id": "x", "object": "chat.completion", "created": int(time.time()), "model": body.get("model"),
               "choices": [{"index": 0, "message": {"role": "assistant", "content": reply}, "finish_reason": "stop"}],
               "usage": {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}}
        data = json.dumps(out).encode()
        self.send_response(200)
        self.send_header("content-type", "application/json")
        self.send_header("content-length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)


ThreadingHTTPServer(("127.0.0.1", int(sys.argv[1])), Handler).serve_forever()
