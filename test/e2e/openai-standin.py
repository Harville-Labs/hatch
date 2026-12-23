"""A stand-in OpenAI-compatible model server for the e2e test: python3 openai-standin.py PORT MODEL [KEY].

It lists MODEL at /v1/models and answers every chat completion, streamed or not, with REPLY. Given KEY, it
refuses requests without the header `Authorization: Bearer KEY`.
"""

import json
import sys
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

PORT, MODEL = int(sys.argv[1]), sys.argv[2]
KEY = sys.argv[3] if len(sys.argv) > 3 else ""
REPLY = "hello from the stand-in model server"


class Handler(BaseHTTPRequestHandler):
    def reply(self, code, body, ctype="application/json"):
        data = body.encode()
        self.send_response(code)
        self.send_header("Content-Type", ctype)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def authorized(self):
        if KEY and self.headers.get("Authorization") != "Bearer " + KEY:
            self.reply(401, json.dumps({"error": {"message": "bad API key"}}))
            return False
        return True

    def do_GET(self):
        if self.path == "/health":
            self.reply(200, "")
        elif self.path != "/v1/models":
            self.reply(404, "{}")
        elif self.authorized():
            self.reply(
                200, json.dumps({"object": "list", "data": [{"id": MODEL, "object": "model"}]})
            )

    def do_POST(self):
        request = json.loads(self.rfile.read(int(self.headers.get("Content-Length") or 0)) or b"{}")
        if self.path != "/v1/chat/completions":
            return self.reply(404, "{}")
        if not self.authorized():
            return None
        base = {"id": "standin", "created": int(time.time()), "model": MODEL}
        usage = {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}
        if not request.get("stream"):
            message = {"role": "assistant", "content": REPLY}
            choice = {"index": 0, "message": message, "finish_reason": "stop"}
            return self.reply(
                200, json.dumps(dict(base, object="chat.completion", choices=[choice], usage=usage))
            )
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.end_headers()
        chunks = [
            [{"index": 0, "delta": {"role": "assistant", "content": REPLY}, "finish_reason": None}],
            [{"index": 0, "delta": {}, "finish_reason": "stop"}],
        ]
        for choices in chunks:
            chunk = dict(base, object="chat.completion.chunk", choices=choices)
            self.wfile.write(b"data: " + json.dumps(chunk).encode() + b"\n\n")
        final = dict(base, object="chat.completion.chunk", choices=[], usage=usage)
        self.wfile.write(b"data: " + json.dumps(final).encode() + b"\n\ndata: [DONE]\n\n")


ThreadingHTTPServer(("0.0.0.0", PORT), Handler).serve_forever()
