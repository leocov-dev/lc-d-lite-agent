"""Spike 5 stand-in captive portal. Answers every path with a page that is
not an OS "success" response, so phones and laptops open a portal sheet."""
import http.server
import sys

PAGE = b"""<!doctype html><meta name=viewport content="width=device-width">
<title>Kiosk setup</title><h1>Kiosk setup</h1><p>Spike 5 captive portal works.</p>"""


class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.send_header("Content-Type", "text/html")
        self.send_header("Content-Length", str(len(PAGE)))
        self.send_header("Cache-Control", "no-store")
        self.end_headers()
        self.wfile.write(PAGE)
        print(f"{self.client_address[0]} {self.headers.get('Host')} {self.path} "
              f"{self.headers.get('User-Agent', '')[:60]}", flush=True)

    do_POST = do_GET

    def log_message(self, *a):
        pass


http.server.ThreadingHTTPServer(("0.0.0.0", int(sys.argv[1]) if len(sys.argv) > 1 else 80), H).serve_forever()
