// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

package main

import (
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"strings"
)

// La finestra dell'icona è una piccola pagina servita dall'agente solo su 127.0.0.1, con un
// token casuale nel percorso: nessun altro programma o utente la usa senza conoscerlo.
// L'agente non decide nulla: chiede al servizio (riepilogo) e gli passa le richieste.

//go:embed risorse/finestra.html
var paginaFinestra []byte

//go:embed risorse/icona-64.png
var iconaPNG64 []byte

// Fonte: da dove la finestra prende i dati (il servizio, tramite il canale; nei test, finta).
type Fonte interface {
	Riepilogo() (Riepilogo, error)
	Chiedi(Richiesta) (string, error)
}

type Finestra struct {
	token string
	fonte Fonte
}

func NuovaFinestra(fonte Fonte) (*Finestra, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return &Finestra{token: hex.EncodeToString(b), fonte: fonte}, nil
}

// Avvia ascolta su una porta libera di 127.0.0.1 e restituisce l'indirizzo della pagina.
func (f *Finestra) Avvia() (string, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	go func() { _ = http.Serve(l, f) }()
	return "http://" + l.Addr().String() + "/" + f.token + "/", nil
}

func (f *Finestra) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	parti := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/"), "/", 2)
	if len(parti) != 2 || subtle.ConstantTimeCompare([]byte(parti[0]), []byte(f.token)) != 1 {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	switch {
	case parti[1] == "" && r.Method == http.MethodGet:
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src 'self'; connect-src 'self'")
		_, _ = w.Write(paginaFinestra)
	case parti[1] == "icona.png" && r.Method == http.MethodGet:
		h.Set("Content-Type", "image/png")
		_, _ = w.Write(iconaPNG64)
	case parti[1] == "riepilogo" && r.Method == http.MethodGet:
		rp, err := f.fonte.Riepilogo()
		if err != nil {
			rispondi(w, http.StatusServiceUnavailable, map[string]string{"errore": err.Error()})
			return
		}
		rispondi(w, http.StatusOK, rp)
	case parti[1] == "chiedi" && r.Method == http.MethodPost:
		// Solo dalla pagina stessa: niente richieste da altri siti aperti nel browser.
		if r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "", http.StatusUnsupportedMediaType)
			return
		}
		var q Richiesta
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&q) != nil || !q.Valida() {
			rispondi(w, http.StatusBadRequest, map[string]string{"errore": "Richiesta non valida."})
			return
		}
		msg, err := f.fonte.Chiedi(q)
		if err != nil {
			rispondi(w, http.StatusServiceUnavailable, map[string]string{"errore": err.Error()})
			return
		}
		rispondi(w, http.StatusOK, map[string]string{"messaggio": msg})
	default:
		http.NotFound(w, r)
	}
}

func rispondi(w http.ResponseWriter, codice int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(codice)
	_ = json.NewEncoder(w).Encode(v)
}
