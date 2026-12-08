// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build windows || linux || darwin

package main

import "errors"

// fonteServizio: la finestra dell'icona parla con il servizio attraverso il canale protetto.
type fonteServizio struct{}

func (fonteServizio) Riepilogo() (Riepilogo, error) {
	r, err := parla(Segnalazione{Tipo: "riepilogo"})
	if err != nil {
		return Riepilogo{}, err
	}
	if r.Riepilogo == nil {
		return Riepilogo{}, errors.New("il servizio EduWISP non risponde")
	}
	return *r.Riepilogo, nil
}

func (fonteServizio) Chiedi(q Richiesta) (string, error) {
	r, err := parla(Segnalazione{Tipo: "chiedi", Richiesta: &q})
	if err != nil {
		return "", err
	}
	if !r.Ok {
		return "", errors.New(r.Messaggio)
	}
	return r.Messaggio, nil
}
