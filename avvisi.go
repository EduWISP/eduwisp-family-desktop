// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

package main

import (
	"strconv"
	"time"
)

// Avvisi decide quando avvisare chi usa il computer: il preavviso di 2 minuti (programma, tempo
// di oggi, notte) e gli avvisi a 10 e a 5 minuti dalla fine del tempo. Ogni avviso una volta sola.
type Avvisi struct {
	giorno     string
	avvisatoA  int64
	preavvisi  map[string]time.Time
	ultimoSito string // ora (RFC 3339) dell'ultimo sito bloccato già mostrato
}

// Prossimo: l'avviso da mostrare adesso per questo riepilogo, se c'è.
func (a *Avvisi) Prossimo(rp *Riepilogo, adesso time.Time) (titolo, testo string, ok bool) {
	if rp == nil {
		return "", "", false
	}
	if oggi := adesso.Format("2006-01-02"); a.giorno != oggi {
		a.giorno, a.avvisatoA = oggi, 0
	}
	if pv := rp.Preavviso; pv != nil {
		if quando, visto := a.preavvisi[pv.Chiave]; !visto || adesso.Sub(quando) >= 3*time.Minute {
			if a.preavvisi == nil {
				a.preavvisi = map[string]time.Time{}
			}
			a.preavvisi[pv.Chiave] = adesso
			return pv.Titolo, pv.Testo, true
		}
	}
	// Sito bloccato dal filtro web: una volta per blocco, solo se è appena successo.
	if len(rp.SitiBloccati) > 0 {
		b := rp.SitiBloccati[0]
		if t, err := time.Parse(time.RFC3339, b.Il); err == nil && b.Il > a.ultimoSito {
			a.ultimoSito = b.Il
			if adesso.Sub(t) < 2*time.Minute {
				return "Sito bloccato", b.Sito + " (" + b.Categoria + "). Se ti serve, chiedi di aprirlo dalla finestra di EduWISP.", true
			}
		}
	}
	soglia := int64(0)
	if rp.Stato == Libero && rp.Rimasti != nil {
		for _, s := range []int64{5, 10} {
			if *rp.Rimasti <= s*60 && *rp.Rimasti > 0 {
				soglia = s
				break
			}
		}
	}
	if soglia != 0 && (a.avvisatoA == 0 || soglia < a.avvisatoA) {
		a.avvisatoA = soglia
		return "Restano " + strconv.FormatInt(soglia, 10) + " minuti",
			"Salva quello che stai facendo. Se ti serve più tempo, chiedilo dall'icona EduWISP.", true
	}
	if soglia == 0 && rp.Rimasti != nil && *rp.Rimasti > 10*60 {
		a.avvisatoA = 0 // il genitore ha dato tempo in più: si riparte
	}
	return "", "", false
}
