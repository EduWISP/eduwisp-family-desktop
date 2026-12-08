# SPDX-License-Identifier: AGPL-3.0-or-later
# Copyright (C) 2026 Michele Salerno e i contributori di EduWISP
"""Server famiglia finto per la prova sul Mac della CI: collega, regole, stato. Solo dati di esempio."""
import datetime
import http.server
import json

REGOLE = {"versione": 1, "figlio": "Prova", "limite_giornaliero": 30, "approva_nuove": True, "app_approvate": ["safari"]}


class Gestore(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def rispondi(self, dati):
        b = json.dumps(dati).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(b)

    def scrivi(self, metodo, corpo=b""):
        print(datetime.datetime.now().strftime("%H:%M:%S"), metodo, self.path, self.headers.get("User-Agent"), corpo[:300], flush=True)

    def do_GET(self):
        self.scrivi("GET")
        self.rispondi({"versione": 1} if self.path.endswith("/novita") else REGOLE)

    def do_POST(self):
        corpo = self.rfile.read(int(self.headers.get("Content-Length", 0)))
        self.scrivi("POST", corpo)
        if self.path.endswith("/collega"):
            self.rispondi({"telefono": "pc-prova", "token": "token-di-prova", "figlio": "Prova"})
        else:
            self.rispondi(REGOLE)


http.server.HTTPServer(("127.0.0.1", 18765), Gestore).serve_forever()
