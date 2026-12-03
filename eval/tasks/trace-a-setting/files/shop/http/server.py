"""A small HTTP server over the routes."""
from http.server import BaseHTTPRequestHandler, HTTPServer

from shop.http import routes


class Handler(BaseHTTPRequestHandler):
    def do_POST(self):
        length = int(self.headers.get("Content-Length", "0"))
        status, body = routes.dispatch(self.path, self.rfile.read(length))
        self.send_response(status)
        self.end_headers()
        self.wfile.write(body)


def serve(port, timeout):
    server = HTTPServer(("", port), Handler)
    server.timeout = timeout
    server.serve_forever()
