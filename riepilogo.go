// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

package main

import (
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Riepilogo: quello che il figlio vede nella finestra dell'icona accanto all'orologio.
type Riepilogo struct {
	Figlio string `json:"figlio"`
	// Secondi che restano oggi; nil = nessun limite di tempo.
	Rimasti *int64 `json:"rimasti"`
	// Minuti al giorno (il limite più stretto) e minuti extra già concessi oggi.
	Limite     *int                 `json:"limite"`
	ExtraOggi  int                  `json:"extra_oggi"`
	UsatiOggi  int64                `json:"usati_oggi"`
	Stato      Motivo               `json:"stato"` // "" = si può usare il PC
	StatoTesto string               `json:"stato_testo"`
	NotteDalle string               `json:"notte_dalle"`
	NotteFino  string               `json:"notte_fino"`
	PausaFino  string               `json:"pausa_fino"`
	SpegniAlle string               `json:"spegni_alle"`
	Programmi  []RiepilogoProgramma `json:"programmi"`
	Collegato  bool                 `json:"collegato"`
	// Tra meno di 2 minuti il programma in primo piano si ferma: l'icona lo dice con un fumetto.
	Preavviso *Preavviso `json:"preavviso,omitempty"`
	// Filtro web (ADR-0042): acceso e ultimi siti bloccati, con il nome della categoria.
	FiltroWeb    bool           `json:"filtro_web"`
	SitiBloccati []SitoBloccato `json:"siti_bloccati,omitempty"`
}

type RiepilogoProgramma struct {
	Pacchetto  string `json:"pacchetto"`
	Nome       string `json:"nome"`
	Secondi    int64  `json:"secondi"`
	Stato      Motivo `json:"stato"` // "" libero, "bloccata", "nuova", "limite_app"...
	StatoTesto string `json:"stato_testo"`
	// Minuti al giorno per questo programma (nil = nessun limite) e secondi che restano.
	Limite  *int   `json:"limite"`
	Rimasti *int64 `json:"rimasti"`
}

// FaiRiepilogo mette insieme regole e uso di oggi, con la stessa logica che blocca i programmi.
func FaiRiepilogo(uso map[string]int64, nomi map[string]string, r Regole, adesso time.Time) Riepilogo {
	rp := Riepilogo{
		Figlio:     r.Figlio,
		ExtraOggi:  r.TempoExtraOggi,
		NotteDalle: r.NotteDalle,
		NotteFino:  r.NotteFino,
		PausaFino:  r.PausaFino,
		SpegniAlle: r.SpegniAlle,
		Programmi:  []RiepilogoProgramma{},
	}
	if v, ok := Rimanenti(uso, &r); ok {
		rp.Rimasti = &v
	}
	switch {
	case r.LimiteGiornaliero != nil && r.LimiteDispositivo != nil:
		l := min(*r.LimiteGiornaliero, *r.LimiteDispositivo)
		rp.Limite = &l
	case r.LimiteGiornaliero != nil:
		rp.Limite = r.LimiteGiornaliero
	case r.LimiteDispositivo != nil:
		rp.Limite = r.LimiteDispositivo
	}
	rp.UsatiOggi = usoDispositivo(uso, &r)
	rp.Stato = Generale(&r, uso, adesso)
	rp.StatoTesto = rp.Stato.Testo()
	// Per i singoli programmi contano solo le loro regole: pausa, notte e tempo finito valgono
	// per tutto il PC e sono già nello stato generale.
	soloApp := r
	soloApp.PausaFino, soloApp.NotteDalle, soloApp.NotteFino = "", "", ""
	soloApp.LimiteGiornaliero, soloApp.LimiteDispositivo = nil, nil
	tutti := usoComplessivo(uso, &r)
	visti := map[string]bool{}
	aggiungi := func(p string) {
		if visti[p] || Nascosto(p) {
			return
		}
		visti[p] = true
		nome := nomi[p]
		if nome == "" {
			nome = NomeLeggibile(p)
		}
		pr := RiepilogoProgramma{Pacchetto: p, Nome: nome, Secondi: uso[p]}
		pr.Stato = Valuta(p, &soloApp, uso, adesso)
		pr.StatoTesto = pr.Stato.Testo()
		if lim, ok := r.LimitiApp[p]; ok {
			tot := lim
			for _, e := range r.TempoExtraApp[p] {
				tot += e.Minuti
			}
			v := int64(tot)*60 - tutti[p]
			if v < 0 {
				v = 0
			}
			pr.Limite, pr.Rimasti = &lim, &v
		}
		rp.Programmi = append(rp.Programmi, pr)
	}
	for p := range uso {
		aggiungi(p)
	}
	for p := range nomi {
		aggiungi(p)
	}
	// Prima quelli da chiedere (bloccati, nuovi, finiti), poi i più usati.
	sort.Slice(rp.Programmi, func(i, j int) bool {
		a, b := rp.Programmi[i], rp.Programmi[j]
		if (a.Stato != Libero) != (b.Stato != Libero) {
			return a.Stato != Libero
		}
		if a.Secondi != b.Secondi {
			return a.Secondi > b.Secondi
		}
		return a.Nome < b.Nome
	})
	return rp
}

// Richiesta del figlio dalla finestra: minuti in più per tutto il PC o per un programma.
type Richiesta struct {
	Minuti    int    `json:"minuti"`
	Pacchetto string `json:"pacchetto"`
	Nome      string `json:"nome"`
	Nota      string `json:"nota"`
	// Sito bloccato dal filtro web che il figlio chiede di aprire (ADR-0042); con Minuti a zero.
	Sito string `json:"sito,omitempty"`
	// Richiesta di aiuto (ADR-0043): va solo ai familiari; con Minuti a zero.
	Aiuto *RichiestaAiuto `json:"aiuto,omitempty"`
}

// RichiestaAiuto: «sono in pericolo» (danger) o bullismo (bullying), con testo facoltativo.
type RichiestaAiuto struct {
	Tipo     string `json:"tipo"`
	Testo    string `json:"testo"`
	Luogo    string `json:"luogo"`
	DaQuando string `json:"da_quando"`
}

var luoghiAiuto = map[string]bool{"": true, "scuola": true, "online": true, "fuori": true}

func (a *RichiestaAiuto) valida() bool {
	return (a.Tipo == "danger" || a.Tipo == "bullying") && luoghiAiuto[a.Luogo] &&
		utf8.RuneCountInString(a.Testo) <= 2000 && utf8.RuneCountInString(a.DaQuando) <= 100
}

// MinutiAmmessi: le scelte della finestra; il server ha comunque il suo controllo.
var MinutiAmmessi = map[int]bool{15: true, 30: true, 60: true, 120: true}

// Valida controlla una richiesta prima di mandarla al genitore.
func (q *Richiesta) Valida() bool {
	if q.Aiuto != nil {
		return q.Minuti == 0 && q.Pacchetto == "" && q.Sito == "" && q.Nota == "" && q.Aiuto.valida()
	}
	if q.Sito != "" {
		n := normalizzaNome(q.Sito)
		return q.Minuti == 0 && q.Pacchetto == "" && len(q.Nota) <= 200 && len(n) <= 253 && strings.Contains(n, ".") && !strings.ContainsAny(n, " /\\\"<>")
	}
	if !MinutiAmmessi[q.Minuti] || len(q.Nota) > 200 || len(q.Pacchetto) > 255 || len(q.Nome) > 100 {
		return false
	}
	return q.Pacchetto == "" || !Nascosto(q.Pacchetto)
}

// rigaTempo: «Restano 1 h 20 min oggi», o lo stato del PC.
func rigaTempo(r *Riepilogo) string {
	switch {
	case r == nil:
		return "Controllo familiare"
	case r.Stato != Libero:
		return r.Stato.Testo()
	case r.Rimasti == nil:
		return "Oggi nessun limite di tempo"
	}
	return "Restano " + durataBreve(*r.Rimasti) + " oggi"
}

func durataBreve(sec int64) string {
	if sec < 0 {
		sec = 0
	}
	h, m := sec/3600, (sec%3600)/60
	switch {
	case h > 0 && m > 0:
		return strconv.FormatInt(h, 10) + " h " + strconv.FormatInt(m, 10) + " min"
	case h > 0:
		return strconv.FormatInt(h, 10) + " h"
	}
	return strconv.FormatInt(m, 10) + " min"
}

// SecondiPreavviso: quanto prima del blocco si avvisa chi usa il PC.
const SecondiPreavviso = 120

// Preavviso: il fumetto da mostrare una volta sola (stessa Chiave entro 3 minuti = già annunciato).
type Preavviso struct {
	Chiave string `json:"chiave"`
	Titolo string `json:"titolo"`
	Testo  string `json:"testo"`
}

// NuovoPreavviso: «Tra 2 minuti Steam si chiude», «… finisce il tempo di oggi», «… inizia la notte».
func NuovoPreavviso(p, nome string, secondi int64, m Motivo) *Preavviso {
	minuti := (secondi + 59) / 60
	tra := "Tra " + strconv.FormatInt(minuti, 10) + " minuti"
	if minuti == 1 {
		tra = "Tra 1 minuto"
	}
	var testo, chiave string
	switch m {
	case LimiteApp:
		testo, chiave = tra+" "+nome+" si chiude.", "app:"+p
	case Notte:
		testo, chiave = tra+" inizia la notte e il computer si blocca.", string(m)
	default:
		testo, chiave = tra+" finisce il tempo di oggi.", string(m)
	}
	return &Preavviso{
		Chiave: chiave,
		Titolo: testo,
		Testo:  "Salva quello che stai facendo. Se ti serve più tempo, chiedilo dall'icona EduWISP.",
	}
}
