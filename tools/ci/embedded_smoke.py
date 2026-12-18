"""Call the exported shared-library ABI without opening a server socket."""
import base64
import ctypes
import json
import os
import sys
import tempfile

ORIGIN = "https://appassets.androidplatform.net"
lib = ctypes.CDLL(sys.argv[1])
lib.KartSimOpen.argtypes = [ctypes.c_char_p]
lib.KartSimOpen.restype = ctypes.c_int
lib.KartSimDispatch.argtypes = [ctypes.c_char_p, ctypes.c_int]
lib.KartSimDispatch.restype = ctypes.c_void_p
lib.KartSimFree.argtypes = [ctypes.c_void_p]
lib.KartSimFree.restype = None
lib.KartSimClose.restype = None


def request(path, method="GET", body=None, token="", origin=ORIGIN):
    raw = json.dumps(dict(origin=origin, path=path, method=method, token=token,
                          body=base64.b64encode(json.dumps(body).encode()).decode() if body else "")).encode()
    reply = lib.KartSimDispatch(raw, len(raw))
    assert reply, "missing native response"
    try:
        envelope = json.loads(ctypes.string_at(reply))
        return envelope["status"], json.loads(base64.b64decode(envelope["body"]))
    finally:
        lib.KartSimFree(reply)


with tempfile.TemporaryDirectory() as directory:
    assert lib.KartSimOpen(os.fsencode(directory)) == 1
    try:
        assert request("/api/account", origin="https://example.invalid")[0] == 403
        assert request("/multiplayer/auth/config")[1]["backendOrigin"] == ORIGIN
        status, account = request("/multiplayer/auth/register", "POST",
                                  dict(username="native_smoke", nickname="Native Smoke", password="test-only-password"))
        assert status == 200
        token = account["token"]
    finally:
        lib.KartSimClose()

    assert lib.KartSimOpen(os.fsencode(directory)) == 1
    try:
        status, body = request("/api/account", token=token)
        assert status == 200 and body["account"]["username"] == "native_smoke"
    finally:
        lib.KartSimClose()
print("PASS: native ABI account registration and reopen, fixed origin, and owned response buffers")
