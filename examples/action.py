"""A fixed action with retries, optional Chat or a separate SSE trial. Python 3.10+."""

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
STREAM = "/v1beta/models/shared:streamGenerateContent?alt=sse"
ALIAS = "/action-stream?alt=sse"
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


def check_id(receipt):
    if not receipt or not re.fullmatch("[0-9a-f]{32}", receipt):
        raise RuntimeError("Missing gateway request ID")


def local_trace(receipt):
    check_id(receipt)
    # Only the local operator CLI can inspect the purchase.
    binary = Path(__file__).resolve().parents[1] / ("legato.exe" if os.name == "nt" else "legato")
    return json.loads(subprocess.check_output([binary, "trace", "-id", receipt], timeout=15))


def verify(receipt, model, posted, cost):
    check_id(receipt)
    for _ in range(100):
        _, status = exchange("/_legato/requests/" + receipt, 200)
        if status["settlement"] != "open":
            break
        time.sleep(0.05)
    if (status["delivery"], status["settlement"], status["posted"]) != ("written", "captured", posted):
        raise RuntimeError("Check the original receipt before retrying")
    trace = local_trace(receipt)
    attempts = trace["attempts"]
    if (trace["model"] != model or trace["posted"] != posted or len(attempts) != 1
            or attempts[0]["cost"] != cost or attempts[0]["state"] != "succeeded"):
        raise RuntimeError("Unexpected purchase")
    print(f"{model}: one attempt, charged {posted}, purchase {cost}.")
    return trace


def release(quit_early):
    # Signal only the synthetic peer. Never send the gateway key here.
    conn = http.client.HTTPConnection("127.0.0.1", 59188, timeout=5)
    try:
        path = "/fixture/interrupt" if quit_early else "/fixture/finish"
        conn.request("POST", path, b"", {"Content-Type": "application/json"})
        if conn.getresponse().status != 204:
            raise RuntimeError("The simulator is not waiting for a decision")
    finally:
        conn.close()


def event(reply, text, final=False):
    line = reply.readline(4097)
    if len(line) > 4096 or not line.startswith(b"data: ") or reply.readline(2) != b"\n":
        raise RuntimeError("Expected one complete event")
    value = json.loads(line[6:])
    item = {"content": {"role": "model", "parts": [{"text": text}]}}
    expected = {"modelVersion": "shared", "candidates": [item]}
    if final:
        item["finishReason"] = "STOP"
        expected["usageMetadata"] = {"promptTokenCount": 5, "cachedContentTokenCount": 2,
                                     "candidatesTokenCount": 2, "totalTokenCount": 7}
    if value != expected:
        raise RuntimeError("Unexpected event or cumulative counts")


def retry(operation, receipt):
    if exchange(STREAM, 409, operation=operation, payload=TURN)[0] != receipt:
        raise RuntimeError("Missing original receipt on canonical path")


def stream_trial(operation, interrupt):
    for bad in ["/action-stream", ALIAS + "&alt=sse", ALIAS + "&extra=x"]:
        if exchange(bad, 400, operation=operation, payload=TURN)[0] is not None:
            raise RuntimeError("Unexpected query admitted")
    conn = http.client.HTTPConnection("127.0.0.1", 8080, timeout=10)
    try:
        conn.request("POST", ALIAS, json.dumps(TURN), {
            "Authorization": "Bearer " + os.environ["LEGATO_KEY_LOCAL"],
            "Idempotency-Key": operation, "Content-Type": "application/json", "Accept": "text/event-stream"})
        reply = conn.getresponse()
        if reply.status != 200 or reply.getheader("Content-Type") != "text/event-stream":
            raise RuntimeError("Stream unavailable")
        receipt = reply.getheader("X-Legato-Request-Id")
        event(reply, "pi")
        early = local_trace(receipt)
        if (early["state"] != "sent" or early.get("evidence") is not None or early["posted"] is not None
                or len(early["attempts"]) != 1 or not early["attempts"][0].get("permit_at")
                or early["attempts"][0]["cost"] is not None):
            raise RuntimeError("Unexpected progress receipt")
        retry(operation, receipt)
        print("pi. One permit, no terminal evidence. In-flight retry returned the original ID.", flush=True)
        release(interrupt)
        if interrupt:
            if reply.read(4097) != b'event: error\ndata: {"error":{"code":"stream_interrupted"}}\n\n':
                raise RuntimeError("Unexpected interruption")
        else:
            event(reply, "ne", final=True)
            if reply.read(1):
                raise RuntimeError("Unexpected data after completion")
    finally:
        conn.close()
    retry(operation, receipt)
    if interrupt:
        row = local_trace(receipt)
        if (row["state"] != "unknown" or row["delivery"] != "interrupted" or row["posted"] is not None
                or row["settlement"] != "open" or row.get("evidence") is not None or len(row["attempts"]) != 1
                or row["attempts"][0]["cost"] is not None or row["attempts"][0]["max_cost"] != 40):
            raise RuntimeError("Unexpected charge or retry after interruption")
        print("Interrupted. Unknown attempt, no capture, purchase unresolved. Retry returned the original ID.")
    else:
        row = verify(receipt, "text", 14, 21)
        units = {"input": 3, "cached": 2, "output": 2}
        if row["evidence"] != {"state": "verified", "units": units}:
            raise RuntimeError("Unexpected normalized units")
        print("pine. 3 ordinary input, 2 cached, 2 output. Final retry returned the original ID.")
    if exchange("/receipts", 200)[1] != {"received": 1, "accepted": 1}:
        raise RuntimeError("Expected just one upstream request")
    print("Simulator received and accepted one request.")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--stream", action="store_true", help="use the separate event site")
    mode.add_argument("--with-chat", action="store_true", help="also buy one Chat reply")
    parser.add_argument("--interrupt", action="store_true", help="end the stream after its first event")
    args = parser.parse_args()
    if args.interrupt and not args.stream:
        parser.error("--interrupt requires --stream")
    if exchange("/receipts", 200)[1] != {"received": 0, "accepted": 0}:
        raise RuntimeError("Start a fresh action simulator and use a new test database")
    operation = secrets.token_hex(12)
    if args.stream:
        return stream_trial(operation, args.interrupt)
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
