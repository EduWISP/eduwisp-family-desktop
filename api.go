// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Api parla con /api/family/v1/telefono/… (eduwisp-family, ADR-0024), come l'app Android.
type Api struct {
	Server string
	Token  string
	http   *http.Client
}

// ServerValido: solo HTTPS; HTTP solo verso questo computer o la rete di prova di QEMU.
func ServerValido(s string) error {
	u, err := url.Parse(strings.TrimRight(s, "/"))
	if err != nil || u.Host == "" || u.Path != "" || u.RawQuery != "" {
		return fmt.Errorf("indirizzo del server non valido: scrivilo come https://family.example.org")
	}
	if u.Scheme == "https" {
		return nil
	}
	h := u.Hostname()
	if u.Scheme == "http" && (h == "localhost" || h == "127.0.0.1" || h == "10.0.2.2") {
		return nil
	}
	return fmt.Errorf("serve un indirizzo https://")
}

func NuovaApi(server, token string) *Api {
	return &Api{Server: strings.TrimRight(server, "/"), Token: token, http: &http.Client{
		Timeout: 20 * time.Second,
		// Mai seguire un reindirizzamento: il token non deve finire altrove.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport:     &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: 10 * time.Second}).DialContext},
	}}
}

// ErroreApi: il server ha risposto con un errore (codice HTTP e messaggio per l'utente).
type ErroreApi struct {
	Codice    int
	Messaggio string
}

func (e *ErroreApi) Error() string { return e.Messaggio }

func (a *Api) chiama(metodo, percorso string, corpo any, risposta any) error {
	var r io.Reader
	if corpo != nil {
		b, err := json.Marshal(corpo)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(metodo, a.Server+"/api/family/v1/telefono/"+percorso, r)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "EduWISP-Figlio-"+NomeSistema()+"/"+Versione)
	if corpo != nil {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	if a.Token != "" {
		req.Header.Set("Authorization", "Bearer "+a.Token)
	}
	res, err := a.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	dati, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return err
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		var e struct{ Errore, Detail string }
		_ = json.Unmarshal(dati, &e)
		m := e.Errore
		if m == "" {
			m = e.Detail
		}
		if m == "" {
			m = fmt.Sprintf("errore %d", res.StatusCode)
		}
		return &ErroreApi{res.StatusCode, m}
	}
	if risposta != nil {
		return json.Unmarshal(dati, risposta)
	}
	return nil
}

// ScaricaLista salva in [dest] il filtro di Bloom di una categoria del filtro web (ADR-0042).
func (a *Api) ScaricaLista(categoria, dest string) error {
	req, err := http.NewRequest(http.MethodGet, a.Server+"/api/family/v1/telefono/filtro-web/liste/"+categoria, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "EduWISP-Figlio-"+NomeSistema()+"/"+Versione)
	req.Header.Set("Authorization", "Bearer "+a.Token)
	c := *a.http
	c.Timeout = 5 * time.Minute
	res, err := c.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return &ErroreApi{res.StatusCode, fmt.Sprintf("errore %d", res.StatusCode)}
	}
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, io.LimitReader(res.Body, 128<<20))
	if e := f.Close(); err == nil {
		err = e
	}
	return err
}

// SitoBloccato: al server solo il nome del sito e la categoria, mai la navigazione.
func (a *Api) SitoBloccato(sito, categoria string) error {
	return a.chiama(http.MethodPost, "filtro-web/bloccato", map[string]string{"sito": sito, "categoria": categoria}, nil)
}

// ChiediSito: il figlio chiede di aprire un sito bloccato; decide il genitore.
// ChiediAiuto (ADR-0043): la richiesta arriva solo ai familiari, con un avviso prioritario.
func (a *Api) ChiediAiuto(r RichiestaAiuto) error {
	return a.chiama(http.MethodPost, "aiuto", r, nil)
}

func (a *Api) ChiediSito(sito, nota string) error {
	return a.chiama(http.MethodPost, "filtro-web/richiesta", map[string]string{"sito": sito, "nota": nota}, nil)
}

// Collegamento: risposta di /collega, mostrata una sola volta.
type Collegamento struct {
	Telefono string `json:"telefono"`
	Token    string `json:"token"`
	Figlio   string `json:"figlio"`
}

func (a *Api) Collega(codice, modello string) (Collegamento, error) {
	var c Collegamento
	err := a.chiama("POST", "collega", map[string]string{"codice": codice, "modello": modello, "versione": Versione, "tipo": "computer"}, &c)
	return c, err
}

// Novita: versione delle regole (leggera, si chiede spesso).
func (a *Api) Novita() (int, error) {
	var n struct{ Versione int }
	err := a.chiama("GET", "novita", nil, &n)
	return n.Versione, err
}

func (a *Api) Regole() (Regole, error) {
	var r Regole
	err := a.chiama("GET", "regole", nil, &r)
	return r, err
}

// UsoApp è il tempo di oggi di un programma.
type UsoApp struct {
	Pacchetto string `json:"pacchetto"`
	Nome      string `json:"nome"`
	Secondi   int64  `json:"secondi"`
}

// AppNota è un programma visto su questo computer.
type AppNota struct {
	Pacchetto string `json:"pacchetto"`
	Nome      string `json:"nome"`
}

// Stato: uso di oggi e protezioni; l'elenco dei programmi solo quando cambia. Mai la posizione.
func (a *Api) Stato(uso []UsoApp, protezioni map[string]bool, app []AppNota, agg *Aggiornamento) (Regole, error) {
	corpo := map[string]any{"versione": Versione, "protezioni": protezioni, "uso": uso, "funzioni": funzioniApp}
	if app != nil {
		corpo["app"] = app
	}
	if agg != nil {
		corpo["aggiornamento"] = map[string]any{"disponibile": agg.Versione, "sicurezza": agg.Sicurezza}
	}
	var r Regole
	err := a.chiama("POST", "stato", corpo, &r)
	return r, err
}

// TempoExtra chiede minuti in più al genitore: per tutto il PC, o per un programma se c'è [pacchetto].
func (a *Api) TempoExtra(minuti int, nota, pacchetto, nome string) error {
	corpo := map[string]any{"minuti": minuti, "nota": nota}
	if pacchetto != "" {
		corpo["pacchetto"], corpo["nome"] = pacchetto, nome
	}
	return a.chiama("POST", "tempo-extra", corpo, nil)
}

func (a *Api) ChiediRimozione() (Regole, error) {
	var r Regole
	err := a.chiama("POST", "rimozione", map[string]any{}, &r)
	return r, err
}
