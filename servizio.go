// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build windows

package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Segnalazione dell'agente: quale processo è in primo piano e da quanto il figlio non tocca nulla.
type Segnalazione struct {
	Tipo     string `json:"tipo"` // "uso" oppure "rimozione"
	Pid      uint32 `json:"pid"`
	Inattivo uint32 `json:"inattivo"`
}

type Risposta struct {
	Ok        bool   `json:"ok"`
	Messaggio string `json:"messaggio,omitempty"`
}

type servizio struct {
	conf    Configurazione
	api     *Api
	stato   *Stato
	exe     string
	mu      sync.Mutex
	ultima  time.Time // ultima segnalazione dell'agente
	pid     uint32
	sess    uint32
	inatt   uint32
	avvisi  map[string]time.Time
	mAvvisi sync.Mutex
	rimuovi bool
}

func registro() {
	p := filepath.Join(CartellaDati(), "registro.log")
	if fi, err := os.Stat(p); err == nil && fi.Size() > 1<<20 {
		_ = os.Rename(p, p+".1")
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err == nil {
		log.SetOutput(f)
	}
}

// Servizio: il cuore del controllo, come SYSTEM.
func Servizio() {
	registro()
	err := AvviaServizio(NomeServizio, func(fermati <-chan struct{}) {
		s := &servizio{stato: NuovoStato(), avvisi: map[string]time.Time{}}
		s.exe, _ = os.Executable()
		if err := caricaJSON(FileConfigurazione(), &s.conf); err != nil {
			log.Printf("configurazione mancante: %v", err)
		}
		_ = caricaJSON(FileStato(), s.stato)
		s.api = NuovaApi(s.conf.Server, s.conf.Token)
		s.ciclo(fermati)
	})
	if err != nil {
		log.Printf("avvio del servizio non riuscito: %v", err)
	}
}

func (s *servizio) ciclo(fermati <-chan struct{}) {
	go s.canale()
	battito := time.NewTicker(2 * time.Second)
	defer battito.Stop()
	var versione int
	var ultimoStato, ultimaNovita, ultimoSalvataggio time.Time
	log.Printf("servizio avviato, versione %s", Versione)
	for {
		select {
		case <-fermati:
			_ = s.stato.Salva(FileStato())
			return
		case adesso := <-battito.C:
			s.conta(adesso)
			s.applica(adesso)
			s.agente()
			if s.conf.Token != "" && adesso.Sub(ultimaNovita) >= 15*time.Second {
				ultimaNovita = adesso
				if v, err := s.api.Novita(); err == nil && v != versione {
					if r, err := s.api.Regole(); err == nil {
						s.stato.Aggiorna(r)
						versione = v
					}
				}
			}
			if s.conf.Token != "" && adesso.Sub(ultimoStato) >= 60*time.Second {
				ultimoStato = adesso
				s.invia()
			}
			if adesso.Sub(ultimoSalvataggio) >= 30*time.Second {
				ultimoSalvataggio = adesso
				_ = s.stato.Salva(FileStato())
			}
			if s.rimuovi {
				s.disinstalla()
				return
			}
		}
	}
}

func (s *servizio) invia() {
	uso, app := s.stato.DaInviare()
	r, err := s.api.Stato(uso, s.protezioni(), app)
	if err != nil {
		log.Printf("stato non inviato: %v", err)
		return
	}
	if app != nil {
		s.stato.AppConfermate(len(s.stato.Nomi))
	}
	s.stato.Aggiorna(r)
}

// protezioni: il servizio risponde; l'agente c'è se nessuno è davanti al PC o se si è fatto sentire.
func (s *servizio) protezioni() map[string]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := SessioneConsole()
	agente := sess == nessunaSessione || !SessioneAttiva(sess) || time.Since(s.ultima) < 30*time.Second
	return map[string]bool{"service": true, "agent": agente}
}

// conta: due secondi al programma in primo piano, se il figlio sta usando il PC.
func (s *servizio) conta(adesso time.Time) {
	s.mu.Lock()
	pid, sess, inatt, fresca := s.pid, s.sess, s.inatt, adesso.Sub(s.ultima) < 6*time.Second
	s.mu.Unlock()
	if !fresca || inatt > 300 || sess != SessioneConsole() || !SessioneAttiva(sess) {
		return
	}
	percorso, err := PercorsoDi(pid)
	if err != nil {
		return
	}
	p := Programma(percorso)
	s.stato.Conta(p, NomeLeggibile(p), 2, adesso)
}

func (s *servizio) avvisa(chiave string, ogni time.Duration) bool {
	s.mAvvisi.Lock()
	defer s.mAvvisi.Unlock()
	if t, ok := s.avvisi[chiave]; ok && time.Since(t) < ogni {
		return false
	}
	s.avvisi[chiave] = time.Now()
	return true
}

// applica le regole: il programma in primo piano o tutto il PC.
func (s *servizio) applica(adesso time.Time) {
	sess := SessioneConsole()
	if sess == nessunaSessione || !SessioneAttiva(sess) {
		return
	}
	uso, r := s.stato.Fotografia(adesso)
	if m := Generale(&r, uso, adesso); m != Libero {
		if s.avvisa("tutto", 20*time.Second) {
			go s.fermaTutto(sess, m)
		}
		return
	}
	s.mu.Lock()
	pid, fresca := s.pid, adesso.Sub(s.ultima) < 6*time.Second && s.sess == sess
	s.mu.Unlock()
	if !fresca || pid == 0 {
		return
	}
	percorso, err := PercorsoDi(pid)
	if err != nil {
		return
	}
	p := Programma(percorso)
	m := Valuta(p, &r, uso, adesso)
	if m == Libero {
		return
	}
	if m.Tutto() {
		if s.avvisa("tutto", 20*time.Second) {
			go s.fermaTutto(sess, m)
		}
		return
	}
	if err := Termina(pid); err == nil {
		log.Printf("chiuso %s: %s", p, m)
		if s.avvisa("app:"+p, 30*time.Second) {
			go Messaggio(sess, "EduWISP", NomeLeggibile(p)+": "+m.Testo(), false, 15)
		}
	}
}

// fermaTutto avvisa il figlio e torna alla schermata di accesso; a tempo finito propone di chiedere altri minuti.
func (s *servizio) fermaTutto(sess uint32, m Motivo) {
	if (m == LimiteGiornaliero || m == LimiteDispositivo) && s.conf.Token != "" && s.avvisa("extra", 10*time.Minute) {
		if Messaggio(sess, "EduWISP", m.Testo()+"\n\nVuoi chiedere 15 minuti in più al genitore?", true, 30) {
			if err := s.api.TempoExtra(15, "Dal computer"); err == nil {
				Messaggio(sess, "EduWISP", "Richiesta inviata. Se il genitore dice sì, potrai rientrare.", false, 10)
			}
		}
	} else {
		Messaggio(sess, "EduWISP", m.Testo(), false, 8)
	}
	time.Sleep(3 * time.Second)
	BloccaSessione(sess)
}

// agente: c'è sempre un agente nella sessione di chi usa il PC; se manca (o è stato chiuso) si riavvia.
func (s *servizio) agente() {
	sess := SessioneConsole()
	if sess == nessunaSessione || !SessioneAttiva(sess) {
		return
	}
	for _, p := range Processi() {
		if p.Nome == "eduwisp-figlio.exe" {
			if ps, ok := SessioneDi(p.Pid); ok && ps == sess {
				return
			}
		}
	}
	if s.avvisa("avvio-agente", 10*time.Second) {
		if err := AvviaNellaSessione(sess, s.exe, "agente"); err != nil {
			log.Printf("agente non avviato: %v", err)
		}
	}
}

// canale: riceve le segnalazioni dell'agente; accetta solo il nostro programma.
func (s *servizio) canale() {
	sa, err := sicurezzaCanale()
	if err != nil {
		log.Printf("canale: %v", err)
		return
	}
	for {
		h, err := NuovoCanale(sa)
		if err != nil {
			log.Printf("canale: %v", err)
			time.Sleep(time.Second)
			continue
		}
		go s.cliente(h)
	}
}

func (s *servizio) cliente(h syscall.Handle) {
	defer ChiudiCanale(h)
	pid := ClienteDelCanale(h)
	percorso, err := PercorsoDi(pid)
	if err != nil || !strings.EqualFold(percorso, s.exe) {
		return
	}
	sess, _ := SessioneDi(pid)
	f := os.NewFile(uintptr(h), "canale")
	riga, err := bufio.NewReaderSize(f, 4096).ReadString('\n')
	if err != nil {
		return
	}
	var m Segnalazione
	if json.Unmarshal([]byte(riga), &m) != nil {
		return
	}
	risposta := Risposta{Ok: true}
	switch m.Tipo {
	case "uso":
		// Il processo deve stare nella stessa sessione dell'agente: niente segnalazioni per conto d'altri.
		if ps, ok := SessioneDi(m.Pid); ok && ps == sess {
			s.mu.Lock()
			s.pid, s.sess, s.inatt, s.ultima = m.Pid, sess, m.Inattivo, time.Now()
			s.mu.Unlock()
		}
	case "rimozione":
		risposta = s.chiediRimozione()
	}
	b, _ := json.Marshal(risposta)
	_, _ = f.Write(append(b, '\n'))
}

func (s *servizio) chiediRimozione() Risposta {
	if s.conf.Token == "" {
		s.rimuovi = true
		return Risposta{Ok: true, Messaggio: "Non collegato: disinstallazione in corso."}
	}
	r, err := s.api.ChiediRimozione()
	if err != nil {
		return Risposta{Messaggio: "Non riesco a contattare il server: " + err.Error()}
	}
	s.stato.Aggiorna(r)
	if !r.Protetta() {
		s.rimuovi = true
		return Risposta{Ok: true, Messaggio: "Il genitore ha dato il consenso: disinstallazione in corso."}
	}
	return Risposta{Messaggio: "Serve il consenso del genitore. La richiesta è arrivata nell'app EduWISP Genitore: quando conferma, riprova."}
}

// disinstalla: solo con il consenso. Toglie servizio, voce di disinstallazione e dati; i file li cancella il comando.
func (s *servizio) disinstalla() {
	log.Printf("disinstallazione consentita")
	_ = exec.Command("reg", "delete", ChiaveDisinstalla, "/f").Run()
	_ = exec.Command("icacls", CartellaProgramma(), "/reset", "/T", "/C", "/Q").Run()
	_ = exec.Command("sc.exe", "sdset", NomeServizio, "D:(A;;CCLCSWRPWPDTLOCRRC;;;SY)(A;;CCDCLCSWRPWPDTLOCRSDRCWDWO;;;BA)").Run()
	_ = exec.Command("sc.exe", "delete", NomeServizio).Run()
	_ = os.RemoveAll(CartellaDati())
}

// Agente: nella sessione del figlio, ogni due secondi dice al servizio cosa è in primo piano.
func Agente() {
	for {
		pid := PrimoPiano()
		if pid != 0 {
			_, _ = parla(Segnalazione{Tipo: "uso", Pid: pid, Inattivo: SecondiInattivo()})
		}
		time.Sleep(2 * time.Second)
	}
}

func parla(m Segnalazione) (Risposta, error) {
	var r Risposta
	f, err := os.OpenFile(NomeCanale, os.O_RDWR, 0)
	if err != nil {
		return r, errors.New("il servizio EduWISP non risponde")
	}
	defer f.Close()
	b, _ := json.Marshal(m)
	if _, err := f.Write(append(b, '\n')); err != nil {
		return r, err
	}
	riga, err := bufio.NewReader(f).ReadString('\n')
	if err != nil {
		return r, fmt.Errorf("risposta mancante: %w", err)
	}
	err = json.Unmarshal([]byte(riga), &r)
	return r, err
}
