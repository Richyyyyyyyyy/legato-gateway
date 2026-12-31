"""Check two local image operations with a fixed fixture. Python 3.10+."""

import http.client
import http.server
import json
import os
from pathlib import Path
import re
import secrets
import threading
import time

HERE = Path(__file__).resolve().parent

SAMPLE = json.loads((HERE / "packages/png/local-draw.json").read_bytes())
PNG = SAMPLE["spec"]["meter_test"]["observation"]["b64_json"]
DRAW = "/v1/images/generations"
EDIT = "/v1/images/edits"
TEXT = {"model": "canvas", "prompt": "test", "size": "1536x1024", "n": 1}
INPUTS = {DRAW: TEXT, EDIT: {**TEXT, "image": "data:image/png;base64," + PNG}}


class Peer(http.server.BaseHTTPRequestHandler):
    """Accept only the two sample requests. Never fetch, save or log content."""

    def log_message(self, *_):
        pass

    def do_POST(self):
        self.connection.settimeout(5)
        self.server.received.append(self.path if self.path in INPUTS else "unexpected")
        length = int(self.headers.get("Content-Length", 0))
        if (not 0 < length <= 32768 or self.path not in INPUTS or
                any(k in self.headers for k in ("Authorization", "Cookie", "Idempotency-Key"))):
            self.send_error(400)
            return
        if json.loads(self.rfile.read(length)) != {**INPUTS[self.path], "model": "local-render"}:
            self.send_error(400)
            return
        data = json.dumps({"created": 1777000000, "data": [{"b64_json": PNG}]}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)


def exchange(path, status, operation=None, body=None):
    headers = {"Authorization": "Bearer " + os.environ["LEGATO_KEY_LOCAL"]}
    if body is not None:
        headers.update({"Idempotency-Key": operation, "Content-Type": "application/json"})
    conn = http.client.HTTPConnection("127.0.0.1", 8080, timeout=10)
    try:
        conn.request("POST" if body is not None else "GET", path,
                     json.dumps(body) if body is not None else None, headers)
        reply = conn.getresponse()
        data = reply.read(65537)
        if reply.status != status or len(data) > 65536:
            raise RuntimeError(f"Unexpected HTTP {reply.status} on {path}")
        return reply.getheader("X-Legato-Request-Id"), json.loads(data)
    finally:
        conn.close()


def verify(path, operation):
    body = INPUTS[path]
    receipt, reply = exchange(path, 200, operation, body)
    if not receipt or not re.fullmatch("[0-9a-f]{32}", receipt) or reply["data"] != [{"b64_json": PNG}]:
        raise RuntimeError("Unexpected sample result")
    original, _ = exchange(path.removeprefix("/v1"), 409, operation, body)
    if original != receipt:
        raise RuntimeError("Alias did not return the original receipt")
    for _ in range(100):
        _, row = exchange("/_legato/requests/" + receipt, 200)
        if row["settlement"] != "open":
            break
        time.sleep(0.05)
    expected = {"state": "verified", "units": {"image": {"count": 1, "width": 1536, "height": 1024}}}
    if (row.get("evidence") != expected or row["delivery"] != "written" or
            row["settlement"] != "captured" or row["posted"] != 14):
        raise RuntimeError("Check the original receipt before retrying")
    print(f"{path}: 1 PNG, 1536 x 1024, charged 14. Receipt {receipt}.")
    return receipt


def main():
    # The two operations have separate receipt scopes despite the shared name.
    operation = secrets.token_hex(12)
    with http.server.HTTPServer(("127.0.0.1", 59189), Peer) as peer:
        peer.received = []
        worker = threading.Thread(target=peer.serve_forever, daemon=True)
        worker.start()
        try:
            exchange(DRAW, 400, operation, {**TEXT, "n": 2})
            ids = {verify(path, operation) for path in (DRAW, EDIT)}
            if len(ids) != 2 or peer.received != [DRAW, EDIT]:
                raise RuntimeError("A purchase was repeated or merged")
            print("Two distinct receipts. Two alias retries. Only two upstream requests.")
        finally:
            peer.shutdown()
            worker.join()


if __name__ == "__main__":
    main()
