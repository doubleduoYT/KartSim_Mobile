"""Host smoke test against the actual backend binary; no game assets."""
import base64
import hashlib
import hmac
import json
import pathlib
import secrets
import subprocess
import sys
import tempfile
import urllib.request
import zipfile

def b64(value):
    return base64.urlsafe_b64encode(value).rstrip(b"=").decode("ascii")

with tempfile.TemporaryDirectory() as tmp:
    root = pathlib.Path(tmp)
    archive = root / "fixture.zip"
    with zipfile.ZipFile(archive, "w", compression=zipfile.ZIP_STORED) as z:
        z.writestr("assets/client/index.html", "<!doctype html><title>HGSoft test fixture</title>")
        z.writestr("assets/client/__p3553/test.bin", b"0123456789")
    key = secrets.token_bytes(32)
    child = subprocess.Popen(
        [sys.argv[1], "-data", str(root / "fresh" / "saves"),
         "-listen", "127.0.0.1:0", "-web-zip", str(archive), "-launch-key-stdin"],
        stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
    try:
        child.stdin.write(b64(key) + "\n")
        child.stdin.close()
        origin = None
        for line in child.stdout:
            if line.startswith("KARTSIM_LOCAL_READY "):
                origin = json.loads(line.split(" ", 1)[1])["origin"]
                break
        assert origin and origin.startswith("http://127.0.0.1:")
        challenge = b64(secrets.token_bytes(16))
        request = urllib.request.Request(origin + "/multiplayer/healthz",
            headers={"X-KartSim-Launch-Challenge": challenge})
        with urllib.request.urlopen(request, timeout=5) as r:
            health = json.load(r)
        expected = b64(hmac.new(key, ("kartsim-local/health\n" + origin + "\n" + challenge).encode(), hashlib.sha256).digest())
        assert health["ok"] and hmac.compare_digest(health["launchProof"], expected)
        with urllib.request.urlopen(origin + "/", timeout=5) as r:
            assert b"HGSoft test fixture" in r.read()
        request = urllib.request.Request(origin + "/__p3553/test.bin", headers={"Range":"bytes=2-5"})
        with urllib.request.urlopen(request, timeout=5) as r:
            assert r.status == 206 and r.read() == b"2345"
        assert (root / "fresh" / "saves").is_dir()
        print("PASS: fresh directory, launch proof, archive index, Range 206")
    finally:
        child.terminate()
        try:
            child.wait(timeout=8)
        except subprocess.TimeoutExpired:
            child.kill()
            child.wait()
