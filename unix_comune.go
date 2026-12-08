// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build linux || darwin

package main

// Parti uguali su Linux e macOS: canale (socket Unix), servizio, chiusura dei programmi,
// stato dell'icona e agente unico per sessione.

import (
	"errors"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"
)

// Termina chiude il processo: prima con garbo (può salvare), dopo 3 secondi per forza.
// Mai un processo di root: le regole valgono per i programmi di chi usa il PC.
func Termina(pid uint32) error {
	if uid, ok := SessioneDi(pid); !ok || uid == 0 {
		return errors.New("processo non chiudibile")
	}
	if err := syscall.Kill(int(pid), syscall.SIGTERM); err != nil {
		return err
	}
	go func() {
		time.Sleep(3 * time.Second)
		_ = syscall.Kill(int(pid), syscall.SIGKILL)
	}()
	return nil
}

// AscoltaCanale riceve le segnalazioni; [gestisci] riceve la connessione e il processo che l'ha aperta.
func AscoltaCanale(gestisci func(rw io.ReadWriter, pid uint32)) {
	_ = os.Remove(NomeCanale)
	l, err := net.Listen("unix", NomeCanale)
	if err != nil {
		log.Printf("canale: %v", err)
		return
	}
	// Chiunque può connettersi (l'agente gira come il figlio); il servizio poi controlla chi è.
	_ = os.Chmod(NomeCanale, 0o666)
	for {
		c, err := l.Accept()
		if err != nil {
			log.Printf("canale: %v", err)
			time.Sleep(time.Second)
			continue
		}
		go func() {
			defer c.Close()
			// La verifica di un aggiornamento scaricato a mano può chiedere qualche decina di secondi.
			_ = c.SetDeadline(time.Now().Add(3 * time.Minute))
			gestisci(c, pidDelCliente(c))
		}()
	}
}

// ApriCanale: il lato dell'agente (o di un comando) per parlare con il servizio.
func ApriCanale() (io.ReadWriteCloser, error) { return net.Dial("unix", NomeCanale) }

// AvviaServizio esegue il ciclo finché systemd non chiede di fermarsi.
func AvviaServizio(nome string, ciclo func(fermati <-chan struct{})) error {
	segnali := make(chan os.Signal, 1)
	signal.Notify(segnali, syscall.SIGTERM, syscall.SIGINT)
	fermati := make(chan struct{})
	go func() {
		<-segnali
		close(fermati)
	}()
	ciclo(fermati)
	return nil
}

// statoIcona: quello che l'icona dell'estensione mostra nella barra in alto e nel suo menu.
type statoIcona struct {
	Aggiornato int64    `json:"aggiornato"`
	Etichetta  string   `json:"etichetta"`
	Titolo     string   `json:"titolo"`
	Righe      []string `json:"righe"`
	Errore     string   `json:"errore,omitempty"`
}

func faiStatoIcona(rp *Riepilogo, err error, adesso time.Time) statoIcona {
	s := statoIcona{Aggiornato: adesso.Unix(), Righe: []string{}}
	if err != nil || rp == nil {
		s.Etichetta, s.Titolo = "!", "EduWISP"
		s.Errore = "Il servizio EduWISP non risponde."
		return s
	}
	s.Titolo = rigaTempo(rp)
	switch {
	case rp.Stato != Libero:
		s.Etichetta = "⏸"
	case rp.Rimasti != nil:
		s.Etichetta = durataBreve(*rp.Rimasti)
	}
	for _, p := range rp.Programmi {
		if len(s.Righe) == 6 {
			break
		}
		riga := p.Nome + " · " + durataBreve(p.Secondi)
		if p.Stato != Libero {
			riga += " · " + p.StatoTesto
		}
		s.Righe = append(s.Righe, riga)
	}
	return s
}

// bloccoAgente resta aperto finché l'agente vive: GNOME all'accesso e il servizio possono
// avviarne uno ciascuno, ma ne resta uno solo.
var bloccoAgente *os.File

// UnicoAgente: true se questo è l'unico agente della sessione.
func UnicoAgente() bool {
	dir := cartellaSessione()
	_ = os.MkdirAll(dir, 0o700)
	f, err := os.OpenFile(filepath.Join(dir, "agente.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return true
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		f.Close()
		return false
	}
	bloccoAgente = f
	return true
}

// AgenteCieco: l'agente non vede la finestra in primo piano.
func AgenteCieco() bool { return senzaVista.Load() }

// senzaVista: l'agente non riesce a sapere cosa è in primo piano (estensione spenta con Wayland).
var senzaVista atomic.Bool
