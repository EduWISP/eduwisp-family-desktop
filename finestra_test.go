// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

package main

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type fonteFinta struct {
	chieste []Richiesta
}

func (f *fonteFinta) Riepilogo() (Riepilogo, error) {
	return Riepilogo{Figlio: "Test", Programmi: []RiepilogoProgramma{}}, nil
}

func (f *fonteFinta) Chiedi(q Richiesta) (string, error) {
	if q.Pacchetto == "rifiuta.exe" {
		return "", errors.New("C'è già una richiesta in attesa.")
	}
	f.chieste = append(f.chieste, q)
	return "Richiesta inviata", nil
}

func TestFinestraSoloConIlToken(t *testing.T) {
	fonte := &fonteFinta{}
	f, err := NuovaFinestra(fonte)
	if err != nil {
		t.Fatal(err)
	}
	url, err := f.Avvia()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(url, "http://127.0.0.1:") {
		t.Fatalf("la finestra deve ascoltare solo su 127.0.0.1: %s", url)
	}
	base := url[:strings.LastIndex(strings.TrimSuffix(url, "/"), "/")+1]
	for _, u := range []string{base, base + "riepilogo", base + "sbagliato/riepilogo", url + "../riepilogo"} {
		r, err := http.Get(u)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		if r.StatusCode != http.StatusNotFound {
			t.Errorf("%s senza token: %d", u, r.StatusCode)
		}
	}
	r, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	pagina, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != 200 || !strings.Contains(string(pagina), "<title>EduWISP</title>") ||
		!strings.Contains(r.Header.Get("Content-Security-Policy"), "default-src 'none'") {
		t.Fatalf("pagina: %d %s", r.StatusCode, r.Header.Get("Content-Security-Policy"))
	}
	r, _ = http.Get(url + "riepilogo")
	corpo, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if !strings.Contains(string(corpo), `"figlio":"Test"`) {
		t.Fatalf("riepilogo: %s", corpo)
	}
	// Le richieste vogliono JSON: un modulo di un altro sito non passa.
	r, _ = http.Post(url+"chiedi", "application/x-www-form-urlencoded", strings.NewReader("minuti=30"))
	r.Body.Close()
	if r.StatusCode != http.StatusUnsupportedMediaType {
		t.Errorf("modulo accettato: %d", r.StatusCode)
	}
	for corpo, atteso := range map[string]int{
		`{"minuti":30,"pacchetto":"steam.exe","nome":"Steam"}`: 200,
		`{"minuti":30}`:                           200,
		`{"minuti":7}`:                            400,
		`{"minuti":30,"pacchetto":"csrss.exe"}`:   400,
		`{"minuti":30,"pacchetto":"rifiuta.exe"}`: 503,
	} {
		r, _ = http.Post(url+"chiedi", "application/json", strings.NewReader(corpo))
		r.Body.Close()
		if r.StatusCode != atteso {
			t.Errorf("%s: %d invece di %d", corpo, r.StatusCode, atteso)
		}
	}
	if len(fonte.chieste) != 2 || fonte.chieste[0].Pacchetto+fonte.chieste[1].Pacchetto != "steam.exe" {
		t.Fatalf("richieste: %+v", fonte.chieste)
	}
}

func TestRiepilogo(t *testing.T) {
	adesso := time.Date(2026, 12, 7, 16, 0, 0, 0, time.Local)
	lim, steam := 120, 60
	r := Regole{
		Figlio:            "Test",
		LimiteGiornaliero: &lim,
		TempoExtraOggi:    15,
		AppBloccate:       []string{"fortnite.exe"},
		LimitiApp:         map[string]int{"steam.exe": steam},
	}
	uso := map[string]int64{"steam.exe": 50 * 60, "chrome.exe": 10 * 60, "csrss.exe": 600}
	nomi := map[string]string{"steam.exe": "Steam", "fortnite.exe": "Fortnite", "csrss.exe": "csrss"}
	rp := FaiRiepilogo(uso, nomi, r, adesso)
	if rp.Rimasti == nil || *rp.Rimasti != (120+15-60-10)*60 || rp.Stato != Libero || *rp.Limite != 120 {
		t.Fatalf("tempo: %+v", rp)
	}
	if len(rp.Programmi) == 0 || rp.Programmi[0].Pacchetto != "fortnite.exe" || rp.Programmi[0].Stato != Bloccata {
		t.Fatalf("prima i bloccati: %+v", rp.Programmi)
	}
	for _, p := range rp.Programmi {
		if strings.Contains(p.Pacchetto, "csrss") {
			t.Fatalf("programma di sistema mostrato: %+v", p)
		}
		if p.Pacchetto == "steam.exe" && (p.Rimasti == nil || *p.Rimasti != 10*60) {
			t.Fatalf("steam: %+v", p)
		}
	}
	// Tempo finito: lo stato è del PC, i programmi non risultano bloccati uno per uno.
	uso["chrome.exe"] = 200 * 60
	rp = FaiRiepilogo(uso, nomi, r, adesso)
	if rp.Stato != LimiteGiornaliero || *rp.Rimasti != 0 {
		t.Fatalf("finito: %+v", rp)
	}
	for _, p := range rp.Programmi {
		if p.Pacchetto == "chrome.exe" && p.Stato != Libero {
			t.Fatalf("chrome: %+v", p)
		}
	}
}

func TestRichiestaValida(t *testing.T) {
	for q, ok := range map[Richiesta]bool{
		{Minuti: 15}:                                 true,
		{Minuti: 120, Pacchetto: "steam.exe"}:        true,
		{Minuti: 0}:                                  false,
		{Minuti: 500}:                                false,
		{Minuti: 30, Pacchetto: "dwm.exe"}:           false,
		{Minuti: 30, Nota: strings.Repeat("x", 201)}: false,
	} {
		if q.Valida() != ok {
			t.Errorf("%+v: %v", q, !ok)
		}
	}
	if durataBreve(4800) != "1 h 20 min" {
		t.Error(durataBreve(4800))
	}
}

func TestRiepilogoDiNotteMostraIBloccati(t *testing.T) {
	r := Regole{NotteDalle: "21:00", NotteFino: "07:00", AppBloccate: []string{"steam.exe"}}
	rp := FaiRiepilogo(map[string]int64{"steam.exe": 0, "chrome.exe": 60}, nil, r, time.Date(2026, 12, 7, 23, 0, 0, 0, time.Local))
	if rp.Stato != Notte || rp.Programmi[0].Pacchetto != "steam.exe" || rp.Programmi[0].Stato != Bloccata || rp.Programmi[1].Stato != Libero {
		t.Fatalf("%+v", rp)
	}
}

func TestTestoPreavviso(t *testing.T) {
	if p := NuovoPreavviso("steam.exe", "Steam", 115, LimiteApp); p.Titolo != "Tra 2 minuti Steam si chiude." || p.Chiave != "app:steam.exe" {
		t.Errorf("%+v", p)
	}
	if p := NuovoPreavviso("", "", 40, Notte); p.Titolo != "Tra 1 minuto inizia la notte e il computer si blocca." {
		t.Errorf("%+v", p)
	}
}

func TestRichiestaDiAiuto(t *testing.T) {
	ok := []Richiesta{
		{Aiuto: &RichiestaAiuto{Tipo: "danger"}},
		{Aiuto: &RichiestaAiuto{Tipo: "bullying", Testo: "mi prendono in giro", Luogo: "online", DaQuando: "ottobre"}},
	}
	for _, q := range ok {
		if !q.Valida() {
			t.Errorf("richiesta di aiuto valida rifiutata: %+v", q.Aiuto)
		}
	}
	no := []Richiesta{
		{Aiuto: &RichiestaAiuto{Tipo: "altro"}},
		{Aiuto: &RichiestaAiuto{Tipo: "bullying", Luogo: "casa"}},
		{Aiuto: &RichiestaAiuto{Tipo: "bullying", Testo: strings.Repeat("a", 2001)}},
		{Minuti: 30, Aiuto: &RichiestaAiuto{Tipo: "danger"}},
		{Sito: "esempio.it", Aiuto: &RichiestaAiuto{Tipo: "danger"}},
	}
	for _, q := range no {
		if q.Valida() {
			t.Errorf("richiesta di aiuto non valida accettata: %+v", q)
		}
	}
}
