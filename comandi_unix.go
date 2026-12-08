// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build linux || darwin

package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Comandi uguali su Linux e macOS (il testo di aiuto «uso» e l'installazione sono di ciascun sistema).

func esegui(nome string, arg ...string) error {
	out, err := exec.Command(nome, arg...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %v %s", nome, strings.Join(arg, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func chiedi(r *bufio.Reader, domanda, predefinito string) string {
	if predefinito != "" {
		fmt.Printf("%s [%s]: ", domanda, predefinito)
	} else {
		fmt.Printf("%s: ", domanda)
	}
	riga, _ := r.ReadString('\n')
	riga = strings.TrimSpace(riga)
	if riga == "" {
		return predefinito
	}
	return riga
}

// copiaFile copia passando da un file temporaneo: il programma in uso non si sovrascrive mai.
func copiaFile(da, a string, permessi os.FileMode) error {
	s, err := os.Open(da)
	if err != nil {
		return err
	}
	defer s.Close()
	tmp := a + ".nuovo"
	d, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, permessi)
	if err != nil {
		return err
	}
	if _, err := io.Copy(d, s); err != nil {
		d.Close()
		return err
	}
	if err := d.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, a)
}

// Disinstalla: chiede il consenso del genitore tramite il servizio; senza consenso non tocca nulla.
func Disinstalla() error {
	if os.Geteuid() != 0 {
		return errors.New("serve un amministratore: scrivi «sudo eduwisp-figlio disinstalla»")
	}
	r, err := parla(Segnalazione{Tipo: "rimozione"})
	if err != nil {
		return err
	}
	if !r.Ok {
		return errors.New(r.Messaggio)
	}
	fmt.Println(r.Messaggio)
	for i := 0; i < 30 && Installato(); i++ {
		time.Sleep(time.Second)
	}
	fmt.Println("EduWISP è stato tolto da questo computer. L'icona di EduWISP sparisce alla prossima uscita dalla sessione.")
	return nil
}

// MostraStato: la diagnosi del servizio, per capire se funziona e quando ha parlato con il server.
func MostraStato() error {
	r, err := parla(Segnalazione{Tipo: "diagnosi"})
	if err != nil {
		return err
	}
	if r.Diagnosi == nil {
		return errors.New("il servizio EduWISP non risponde")
	}
	d := r.Diagnosi
	fmt.Printf("Versione del servizio: %s\nAvviato: %s\nCollegato: %v (%s)\nUltimo contatto con il server: %s\n",
		d.Versione, d.Avviato, d.Collegato, d.Server, d.UltimoContatto)
	if d.UltimoErrore != "" {
		fmt.Printf("Ultimo errore (dal %s): %s\n", d.ErroreDal, d.UltimoErrore)
	}
	return nil
}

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
