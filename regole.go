// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

package main

import (
	"encoding/json"
	"strings"
	"time"
)

// ExtraApp è il tempo extra di oggi per una sola app: Minuti a partire da Da secondi di uso.
type ExtraApp struct {
	Da     int64 `json:"da"`
	Minuti int   `json:"minuti"`
}

func (e ExtraApp) fine() int64 { return e.Da + int64(e.Minuti)*60 }

// Regole ricevute da GET /api/family/v1/telefono/regole (ADR-0024), come sull'app Android.
type Regole struct {
	Versione            int                   `json:"versione"`
	Figlio              string                `json:"figlio"`
	Familiari           []string              `json:"familiari"`
	LimiteGiornaliero   *int                  `json:"limite_giornaliero"`
	TempoExtraOggi      int                   `json:"tempo_extra_oggi"`
	Giorno              string                `json:"giorno"`
	TempoExtraApp       map[string][]ExtraApp `json:"tempo_extra_app"`
	LimiteDispositivo   *int                  `json:"limite_dispositivo"`
	UsoAltri            map[string]int64      `json:"uso_altri"`
	NotteDalle          string                `json:"notte_dalle"`
	NotteFino           string                `json:"notte_fino"`
	AppBloccate         []string              `json:"app_bloccate"`
	SoloScelte          bool                  `json:"solo_scelte"`
	AppScelte           []string              `json:"app_scelte"`
	AppApprovate        *[]string             `json:"app_approvate"`
	LimitiApp           map[string]int        `json:"limiti_app"`
	SempreConsentite    []string              `json:"sempre_consentite"`
	PausaFino           string                `json:"pausa_fino"`
	Maggiorenne         bool                  `json:"maggiorenne"`
	RimozioneConsentita bool                  `json:"rimozione_consentita"`
	// Versione che il genitore ha autorizzato a installare (ADR-0034); vuota = niente da installare.
	AggiornamentoAutorizzato string `json:"aggiornamento_autorizzato"`
	// Ora in cui il genitore vuole il PC spento (RFC 3339); vuota = niente.
	SpegniAlle string `json:"spegni_alle"`
	// Filtro web per età (ADR-0042); nil = server senza filtro.
	FiltroWeb *FiltroWeb `json:"filtro_web"`
}

// Protetta: le protezioni contro la disinstallazione valgono per i minorenni non «liberati».
func (r *Regole) Protetta() bool { return !r.Maggiorenne && !r.RimozioneConsentita }

// Per restituisce le regole senza extra e uso di un giorno passato (PC rimasto senza rete).
func (r Regole) Per(oggi string) Regole {
	if r.Giorno == "" || r.Giorno == oggi {
		return r
	}
	r.TempoExtraOggi = 0
	r.TempoExtraApp = nil
	r.UsoAltri = nil
	return r
}

func leggiRegole(dati []byte) (Regole, error) {
	var r Regole
	err := json.Unmarshal(dati, &r)
	return r, err
}

func contiene(l []string, x string) bool {
	for _, v := range l {
		if v == x {
			return true
		}
	}
	return false
}

// orario legge "21:30" (o "21:30:00") e restituisce i minuti dalla mezzanotte.
func orario(s string) (int, bool) {
	if len(s) < 5 {
		return 0, false
	}
	t, err := time.Parse("15:04", s[:5])
	if err != nil {
		return 0, false
	}
	return t.Hour()*60 + t.Minute(), true
}

func istante(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, strings.Replace(s, " ", "T", 1))
	return t, err == nil
}
