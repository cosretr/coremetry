"""CI denemesi: Coremetry yerine dinler, trace, exception ve dolu profil gelince 0 ile çıkar (en çok 90 sn)."""
import sys, threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import parse_qs, urlparse

traces, profiles, errors, done = 0, 0, 0, threading.Event()


class Handler(BaseHTTPRequestHandler):
    def do_POST(self):
        global traces, profiles, errors
        body = self.read_body()
        url = urlparse(self.path)
        if url.path == "/v1/traces" and b"/orders" in body and b"pyroscope.profile.id" in body:
            traces += 1
        if url.path == "/v1/traces" and b"exception.stacktrace" in body and b"IllegalStateException" in body:
            errors += 1
        if url.path == "/ingest":
            name = parse_qs(url.query).get("name", [""])[0]
            print("profile", name.split("{")[0], len(body), "bytes", flush=True)
            # Örneksiz kayıt birkaç KB'dir; yükü olan uygulamanınki belirgin biçimde büyüktür.
            if name.startswith("coremetry-sample-app") and b'name="jfr"' in body and len(body) > 10_000:
                profiles += 1
        self.send_response(200)
        self.send_header("Content-Length", "0")
        self.end_headers()
        if traces and errors and profiles >= 2:
            done.set()

    def read_body(self):
        if "chunked" not in (self.headers.get("Transfer-Encoding") or "").lower():
            return self.rfile.read(int(self.headers.get("Content-Length") or 0))
        parts = []
        while size := int(self.rfile.readline().split(b";")[0], 16):
            parts.append(self.rfile.read(size))
            self.rfile.readline()
        self.rfile.readline()
        return b"".join(parts)

    def log_message(self, *args):
        pass


server = ThreadingHTTPServer(("127.0.0.1", 18088), Handler)
threading.Thread(target=server.serve_forever, daemon=True).start()
ok = done.wait(90)
print("traces", traces, "profiles", profiles, "exceptions", errors, "OK" if ok else "MISSING")
sys.exit(0 if ok else 1)
