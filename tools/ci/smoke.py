"""Host smoke against the actual backend binary and synthetic game data."""
import base64
from contextlib import contextmanager
import hashlib
import hmac
import json
import pathlib
import queue
import secrets
import subprocess
import sys
import tempfile
import threading
import urllib.request
import zipfile


def b64(value):
    return base64.urlsafe_b64encode(value).rstrip(b"=").decode("ascii")


@contextmanager
def server(saves, archive, listen="127.0.0.1:0"):
    key = secrets.token_bytes(32)
    with subprocess.Popen(
        [sys.argv[1], "-data", str(saves), "-listen", listen,
         "-web-zip", str(archive), "-launch-key-stdin", "-exit-on-stdin-close"],
        stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True,
    ) as child:
        try:
            child.stdin.write(b64(key) + "\n")
            child.stdin.flush()
            ready = queue.Queue(maxsize=1)

            def read_ready():
                for line in child.stdout:
                    if line.startswith("KARTSIM_LOCAL_READY "):
                        ready.put(line)
                        return
                ready.put(None)

            reader = threading.Thread(target=read_ready, daemon=True)
            reader.start()
            try:
                line = ready.get(timeout=10)
            except queue.Empty as error:
                raise AssertionError("Backend readiness timed out") from error
            if line is None:
                raise AssertionError("Backend exited before readiness")
            origin = json.loads(line.split(" ", 1)[1])["origin"]
            assert origin.startswith("http://127.0.0.1:")
            if listen != "127.0.0.1:0":
                assert origin == "http://" + listen
            challenge = b64(secrets.token_bytes(16))
            req = urllib.request.Request(origin + "/multiplayer/healthz",
                headers={"X-KartSim-Launch-Challenge": challenge})
            with urllib.request.urlopen(req, timeout=5) as response:
                health = json.load(response)
            expected = b64(hmac.new(key, ("kartsim-local/health\n" + origin + "\n" + challenge).encode(),
                                    hashlib.sha256).digest())
            assert health["ok"] and hmac.compare_digest(health["launchProof"], expected)
            yield origin
        finally:
            # Closing this pipe simulates Android losing its owning app process.
            child.stdin.close()
            try:
                assert child.wait(timeout=8) == 0
            except subprocess.TimeoutExpired:
                child.kill()
                child.wait()
                raise


def request(origin, path, data=None, token=None):
    headers = {"Authorization": "Bearer " + token} if token else {}
    if data is not None:
        headers["Content-Type"] = "application/json"
    req = urllib.request.Request(origin + path, headers=headers,
        data=json.dumps(data).encode() if data is not None else None)
    with urllib.request.urlopen(req, timeout=5) as response:
        return json.load(response)


with tempfile.TemporaryDirectory() as tmp:
    root = pathlib.Path(tmp)
    saves = root / "fresh" / "saves"
    archive = root / "fixture.zip"
    with zipfile.ZipFile(archive, "w", compression=zipfile.ZIP_STORED) as z:
        z.writestr("assets/client/index.html", "<!doctype html><title>HGSoft test fixture</title>")
        z.writestr("assets/client/__p3553/test.bin", b"0123456789")

    credentials = {"username": "offline_smoke", "password": "test-only-password"}
    result = {"trackId": "ci_test_track", "elapsedMs": 95000,
              "requestId": "ci-practice-result", "mode": "practice", "speed": 0, "booster": 0}
    ranking = "/api/timeattack/ranking?trackId=ci_test_track&speed=0&booster=0"

    with server(saves, archive) as origin:
        with urllib.request.urlopen(origin + "/", timeout=5) as response:
            assert b"HGSoft test fixture" in response.read()
        req = urllib.request.Request(origin + "/__p3553/test.bin", headers={"Range": "bytes=2-5"})
        with urllib.request.urlopen(req, timeout=5) as response:
            assert response.status == 206 and response.read() == b"2345"
        assert saves.is_dir()

        request(origin, "/multiplayer/auth/register", {**credentials, "nickname": "CI Driver"})
        token = request(origin, "/multiplayer/auth/login", credentials)["token"]
        starter = request(origin, "/api/account/starter", {"character": 2, "paint": 6, "dye": 4}, token)
        assert starter["onboarded"]
        settlement = request(origin, "/api/timeattack/settle", result, token)
        assert settlement["newRecord"] and settlement["exp"] > 0 and settlement["lucci"] > 0
        assert settlement["bestMs"] == result["elapsedMs"]
        assert request(origin, "/api/timeattack/settle", result, token) == settlement
        account = request(origin, "/api/account", token=token)

    with server(saves, archive, origin.removeprefix("http://")) as restarted:
        assert restarted == origin
        restored = request(restarted, "/api/account", token=token)
        assert restored["onboarded"]
        assert restored["wallet"] == account["wallet"]
        assert restored["progress"] == account["progress"]
        assert request(restarted, ranking, token=token)["practice"]["bestMs"] == result["elapsedMs"]

    print("PASS: fresh directory, launch proof, ZIP Range, local login, synthetic settlement, pipe shutdown and persistence")
