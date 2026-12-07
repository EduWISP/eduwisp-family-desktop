// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build windows

package main

import (
	"fmt"
	"os"
)

// console: stdin è un vero terminale (la persona ha aperto il programma), non una pipe o un servizio.
func console() bool {
	fi, err := os.Stdin.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func pausa() {
	if console() {
		fmt.Println("Premi Invio per chiudere.")
		fmt.Scanln()
	}
}

const uso = `EduWISP Controllo familiare per Windows

  eduwisp-figlio                              (doppio clic) finestra per installare, aggiornare o togliere
  eduwisp-figlio installa [SERVER] [CODICE]   collega il computer e installa il servizio (amministratore)
  eduwisp-figlio aggiorna [FILE]              propone una versione nuova; si installa dopo «Autorizza» nell'app Genitore
  eduwisp-figlio disinstalla                  toglie tutto, solo con il consenso del genitore (amministratore)
`

func main() {
	// «--esito FILE»: il comando è stato lanciato dall'installatore con la finestra, che legge
	// il risultato da quel file (la console è nascosta: niente «Premi Invio»).
	argomenti, esito := os.Args[1:], ""
	if n := len(argomenti); n >= 2 && argomenti[n-2] == "--esito" {
		argomenti, esito = argomenti[:n-2], argomenti[n-1]
	}
	arg := func(i int) string {
		if i < len(argomenti) {
			return argomenti[i]
		}
		return ""
	}
	comando := arg(0)
	var err error
	riuscito := ""
	switch comando {
	case "servizio":
		Servizio()
	case "agente":
		Agente()
	case "":
		// Doppio clic: la finestra per installare, aggiornare o disinstallare.
		err = Installatore()
	case "installa":
		err = Installa(arg(1), arg(2))
		riuscito = "Fatto: il controllo familiare è attivo su questo computer e si avvia con Windows."
	case "aggiorna":
		err = AggiornaAMano(arg(1))
	case "disinstalla":
		err = Disinstalla()
		riuscito = "EduWISP è stato tolto da questo computer."
	default:
		fmt.Print(uso)
	}
	if esito != "" {
		ScriviEsito(esito, riuscito, err)
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Errore:", err)
		pausa()
		os.Exit(1)
	}
	if comando == "installa" || comando == "disinstalla" || comando == "aggiorna" {
		pausa()
	}
}
