"""Local stored turns or a client-supplied transcript. Python 3.10+."""

import argparse
import http.client
import json
import os
import secrets
import time


def request(path, key, expected, operation=None, payload=None):
    headers = {"Authorization": "Bearer " + key}
    body = None
    if payload is not None:
        headers["Content-Type"] = "application/json"
        headers["Idempotency-Key"] = operation
        body = json.dumps(payload)
    conn = http.client.HTTPConnection("127.0.0.1", 8080, timeout=10)
    try:
        conn.request("GET" if body is None else "POST", path, body, headers)
        response = conn.getresponse()
        data = response.read(65537)
        if response.status not in expected or len(data) > 65536:
            raise RuntimeError(f"Unexpected response on {path}: HTTP {response.status}")
        return response.status, response.getheader("X-Legato-Request-Id"), data
    finally:
        conn.close()


def confirm(key, receipt, *, charge=3, stored=True):
    if not receipt or len(receipt) != 32 or not all(ch in "0123456789abcdef" for ch in receipt):
        raise RuntimeError("Missing gateway receipt")
    lookup = "/_legato/requests/" + receipt
    for _ in range(100):
        status, _, _ = request(lookup + "/reference", key, {204, 404})
        if not stored and status != 404:
            raise RuntimeError("Unexpected stored reference")
        if not stored or status == 204:
            record = json.loads(request(lookup, key, {200})[2])
            if record["settlement"] != "open":
                if record["delivery"] != "written" or record["settlement"] != "captured" or record["posted"] != charge:
                    raise RuntimeError("Unexpected delivery or test charge")
                return
        time.sleep(0.05)
    raise RuntimeError("No confirmation. Check the original receipt before retrying.")


def completed_stream(stream, expected):
    events = [json.loads(line[6:]) for line in stream.splitlines() if line.startswith(b"data: ")]
    text = "".join(e["delta"] for e in events if e["type"] == "response.output_text.delta")
    if text != expected or len(events) != 9 or events[-1]["type"] != "response.completed":
        raise RuntimeError("Incomplete streamed answer")
    return events[-1]["response"]


def stored_turns():
    key, other = os.environ["LEGATO_KEY_LOCAL"], os.environ["LEGATO_KEY_OTHER"]
    path = "/v1/responses"
    operation = secrets.token_hex(12)
    options = {"model": "grove", "store": True, "max_output_tokens": 4}
    first = {**options, "input": "remember oak"}
    _, receipt, body = request(path, key, {200}, operation + "-first", first)
    message = json.loads(body)
    if message["status"] != "completed" or message["output"][0]["content"][0]["text"] != "saved":
        raise RuntimeError("Missing first answer")
    confirm(key, receipt)
    print("First answer: saved. Reference confirmed.")

    follow = {**options, "input": "recall", "previous_response_id": message["id"], "stream": True}
    _, denied, _ = request(path, other, {403}, operation + "-second", follow)
    if denied is not None:
        raise RuntimeError("Unexpected admission for second key")
    _, second, stream = request(path, key, {200}, operation + "-second", follow)
    final = completed_stream(stream, "oak")
    if second == receipt or final["id"] == message["id"]:
        raise RuntimeError("Reused response identity")
    confirm(key, second)
    _, replay, _ = request(path, key, {409}, operation + "-second", follow)
    if replay != second:
        raise RuntimeError("Missing original receipt")
    print("Second answer: oak. 9 events. Other key denied. Replay confirmed.")
    print("Two captures of 3 test credits each.")


def transcript_turns():
    key = os.environ["LEGATO_KEY_LOCAL"]
    path = "/v1/responses"
    history = []
    receipts = set()
    for index, (question, expected) in enumerate(
        [("say oak", "oak"), ("say elm", "elm"), ("first word?", "oak")]
    ):
        history.append({"role": "user", "content": question})
        operation = secrets.token_hex(12)
        payload = {"model": "grove", "input": list(history), "store": False,
                   "max_output_tokens": 4, "stream": index == 1}
        _, receipt, body = request(path, key, {200}, operation, payload)
        answer = completed_stream(body, expected) if payload["stream"] else json.loads(body)
        output = answer["output"]
        if (receipt in receipts or answer["status"] != "completed" or len(output) != 1
                or output[0]["status"] != "completed" or output[0]["content"][0]["text"] != expected):
            raise RuntimeError("Unexpected answer")
        charge = 3 + 2 * index
        if answer["usage"] != {"input_tokens": charge, "input_tokens_details": {"cached_tokens": 1},
                               "output_tokens": 1, "total_tokens": charge + 1}:
            raise RuntimeError("Unexpected synthetic usage")
        confirm(key, receipt, charge=charge, stored=False)
        receipts.add(receipt)
        history.extend(output)
        print(f"Turn {index + 1}: {expected}. Charged {charge} test credits.")
        if index == 1:
            for _ in range(2):
                _, original, _ = request(path, key, {409}, operation, payload)
                if original != receipt:
                    raise RuntimeError("Missing original receipt")
            print("9 events. Both retries returned the original receipt.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--transcript", action="store_true", help="use the local transcript site")
    if parser.parse_args().transcript:
        transcript_turns()
    else:
        stored_turns()
