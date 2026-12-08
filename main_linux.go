// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build linux

package main

import (
	"fmt"
	"os"
)

const uso = `EduWISP Controllo familiare per Linux (Ubuntu e Debian con GNOME)

  sudo ./eduwisp-figlio-linux-amd64 installa [SERVER] [CODICE]
                                   collega il computer e installa il servizio
  eduwisp-figlio stato             versione del servizio e ultimo contatto con il server
  eduwisp-figlio aggiorna [FILE]   propone una versione nuova; si installa dopo «Autorizza» nell'app Genitore
  sudo eduwisp-figlio disinstalla  toglie tutto, solo con il consenso del genitore
`

func main() {
	arg := func(i int) string {
		if i < len(os.Args) {
			return os.Args[i]
		}
		return ""
	}
	var err error
	switch arg(1) {
	case "servizio":
		Servizio()
	case "agente":
		Agente()
	case "installa":
		err = Installa(arg(2), arg(3))
	case "aggiorna":
		err = AggiornaAMano(arg(2))
	case "disinstalla":
		err = Disinstalla()
	case "stato":
		err = MostraStato()
	case "versione", "--version":
		fmt.Println(Versione)
	default:
		fmt.Print(uso)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Errore:", err)
		os.Exit(1)
	}
}
