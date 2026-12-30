"""One fixed action, its retry and an optional separate Chat call. Python 3.10+."""

import argparse
import http.client
import json
import os
from pathlib import Path
import re
import secrets
import subprocess
import time


ACTION = "/v1beta/models/shared:generateContent"
CHAT = "/v1/chat/completions"
TURN = {"contents": [{"role": "user", "parts": [{"text": "hello"}]}],
        "generationConfig": {"maxOutputTokens": 4}}
MESSAGE = {"model": "shared", "messages": [{"role": "user", "content": "hello"}], "max_tokens": 4}


def exchange(path, expected, *, operation=None, payload=None):
    peer = path == "/receipts"
    headers = {} if peer else {"Authorization": "Bearer " + os.environ["LEGATO_KEY_LOCAL"]}
    body = None
    if payload is not None:
        headers.update({"Content-Type": "application/json", "Idempotency-Key": operation})
        body = json.dumps(payload)
    conn = http.client.HTTPConnection("127.0.0.1", 59188 if peer else 8080, timeout=10)
    try:
        conn.request("POST" if body else "GET", path, body, headers)
        reply = conn.getresponse()
        data = reply.read(65537)
        if reply.status != expected or len(data) > 65536:
            raise RuntimeError(f"Unexpected HTTP {reply.status} on {path}")
        return reply.getheader("X-Legato-Request-Id"), json.loads(data)
    finally:
        conn.close()


def verify(receipt, model, posted, cost):
    if not receipt or not re.fullmatch("[0-9a-f]{32}", receipt):
        raise RuntimeError("Missing gateway request ID")
    for _ in range(100):
        _, status = exchange("/_legato/requests/" + receipt, 200)
        if status["settlement"] != "open":
            break
        time.sleep(0.05)
    if (status["delivery"], status["settlement"], status["posted"]) != ("written", "captured", posted):
        raise RuntimeError("Check the original receipt before retrying")
    # Only the local operator CLI can inspect the purchase.
    binary = Path(__file__).resolve().parents[1] / ("legato.exe" if os.name == "nt" else "legato")
    trace = json.loads(subprocess.check_output([binary, "trace", "-id", receipt], timeout=15))
    attempts = trace["attempts"]
    if (trace["model"] != model or trace["posted"] != posted or len(attempts) != 1
            or attempts[0]["cost"] != cost or attempts[0]["state"] != "succeeded"):
        raise RuntimeError("Unexpected purchase")
    print(f"{model}: one attempt, charged {posted}, purchase {cost}.")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--with-chat", action="store_true", help="also buy one Chat reply")
    args = parser.parse_args()
    if exchange("/receipts", 200)[1] != {"received": 0, "accepted": 0}:
        raise RuntimeError("Start a fresh action simulator and use a new test database")
    operation = secrets.token_hex(12)
    for path, payload in [(ACTION, MESSAGE), (CHAT, TURN)]:
        if exchange(path, 400, operation=operation, payload=payload)[0] is not None:
            raise RuntimeError("Wrong input format was admitted")
    receipt, answer = exchange("/action", 200, operation=operation, payload=TURN)
    item = answer["candidates"][0]
    if (answer["modelVersion"] != "shared" or item["finishReason"] != "STOP"
            or item["content"]["parts"] != [{"text": "pine"}]):
        raise RuntimeError("Unexpected action result")
    verify(receipt, "text", 14, 21)
    if exchange(ACTION, 409, operation=operation, payload=TURN)[0] != receipt:
        raise RuntimeError("Retry lost the original receipt")
    changed = {**TURN, "generationConfig": {"maxOutputTokens": 3}}
    if exchange(ACTION, 409, operation=operation, payload=changed)[0] is not None:
        raise RuntimeError("Different limit matched the original operation")
    print("pine. Wrong shapes rejected. Retry returned the original ID. Changed limit conflicted.")
    if args.with_chat:
        other, result = exchange(CHAT, 200, operation=operation, payload=MESSAGE)
        if other == receipt or result["model"] != "shared" or result["choices"][0]["message"]["content"] != "ok":
            raise RuntimeError("Unexpected Chat result or reused receipt")
        verify(other, "chat", 3, 0)
    count = 2 if args.with_chat else 1
    if exchange("/receipts", 200)[1] != {"received": count, "accepted": count}:
        raise RuntimeError("Unexpected simulator count")
    print(f"Simulator received and accepted {count} request(s).")


if __name__ == "__main__":
    main()
