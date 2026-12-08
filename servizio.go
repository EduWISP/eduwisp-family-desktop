// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build windows

package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// Segnalazione dell'agente: quale processo è in primo piano e da quanto il figlio non tocca nulla.
type Segnalazione struct {
	Tipo     string `json:"tipo"` // "uso", "rimozione", "riepilogo", "chiedi" oppure "aggiorna"
	Pid      uint32 `json:"pid"`
	Inattivo uint32 `json:"inattivo"`
	// Solo per "chiedi": la richiesta fatta dalla finestra dell'icona.
	Richiesta *Richiesta `json:"richiesta,omitempty"`
	// Solo per "aggiorna": il programma nuovo scaricato a mano.
	File string `json:"file,omitempty"`
}

type Risposta struct {
	Ok        bool       `json:"ok"`
	Messaggio string     `json:"messaggio,omitempty"`
	Riepilogo *Riepilogo `json:"riepilogo,omitempty"`
	Diagnosi  *Diagnosi  `json:"diagnosi,omitempty"`
}

type servizio struct {
	preavviso        *Preavviso // tra meno di 2 minuti il programma in primo piano si ferma
	conf             Configurazione
	api              *Api
	stato            *Stato
	exe              string
	mu               sync.Mutex
	ultima           time.Time // ultima segnalazione dell'agente
	agenteAssenteDal time.Time // da quando manca l'agente in una sessione aperta
	pid              uint32
	sess             uint32
	inatt            uint32
	avvisi           map[string]time.Time
	mAvvisi          sync.Mutex
	pronto           bool
	rimuovi          bool
	aggDisp          *Aggiornamento // aggiornamento scaricato e verificato, in attesa dell'ok del genitore
	// Ultimo controllo dell'account di chi usa il PC: nil finché non c'è stato nessuno.
	accountStandard *bool
	// Diagnosi: avvio, ultimo contatto riuscito con il server e ultimo errore.
	avviato        time.Time
	ultimoContatto time.Time
	ultimoErrore   string
	erroreDal      time.Time
}

// Diagnosi: lo stato del servizio, mostrato nella finestra del doppio clic.
type Diagnosi struct {
	Versione       string `json:"versione"`
	Avviato        string `json:"avviato"`
	Collegato      bool   `json:"collegato"`
	Server         string `json:"server"`
	UltimoContatto string `json:"ultimo_contatto"`
	UltimoErrore   string `json:"ultimo_errore"`
	ErroreDal      string `json:"errore_dal"`
}

func istanteISO(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}

func (s *servizio) diagnosi() Diagnosi {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Diagnosi{
		Versione: Versione, Avviato: istanteISO(s.avviato), Collegato: s.conf.Token != "", Server: s.conf.Server,
		UltimoContatto: istanteISO(s.ultimoContatto), UltimoErrore: s.ultimoErrore, ErroreDal: istanteISO(s.erroreDal),
	}
}

// esitoServer annota com'è andata una chiamata al server; gli errori vanno nel registro
// (lo stesso errore al massimo ogni 10 minuti, per non riempirlo).
func (s *servizio) esitoServer(cosa string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		if s.ultimoErrore != "" {
			log.Printf("server di nuovo raggiungibile")
		}
		s.ultimoContatto, s.ultimoErrore, s.erroreDal = time.Now(), "", time.Time{}
		return
	}
	testo := cosa + ": " + err.Error()
	if testo != s.ultimoErrore || time.Since(s.erroreDal) > 10*time.Minute {
		log.Printf("server non raggiungibile (%s)", testo)
		s.erroreDal = time.Now()
	}
	s.ultimoErrore = testo
}

// tuttiGliStack: dove si trova ogni goroutine, per capire che cosa ha bloccato il ciclo.
func tuttiGliStack() string {
	b := make([]byte, 1<<20)
	return string(b[:runtime.Stack(b, true)])
}

func registro() {
	p := filepath.Join(CartellaDati(), "registro.log")
	if fi, err := os.Stat(p); err == nil && fi.Size() > 1<<20 {
		_ = os.Rename(p, p+".1")
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err == nil {
		log.SetOutput(f)
		// Qualsiasi errore fatale del processo, in qualunque parte, finisce qui con il punto esatto.
		_ = debug.SetCrashOutput(f, debug.CrashOptions{})
	}
}

// Servizio: il cuore del controllo, come SYSTEM.
func Servizio() {
	registro()
	err := AvviaServizio(NomeServizio, func(fermati <-chan struct{}) {
		// Un errore fatale finisce nel registro con il punto esatto: senza, il servizio sparirebbe
		// in silenzio (Windows lo riavvia, ma nessuno saprebbe perché).
		defer func() {
			if e := recover(); e != nil {
				log.Printf("ERRORE FATALE: %v\n%s", e, debug.Stack())
				panic(e)
			}
		}()
		s := &servizio{stato: NuovoStato(), avvisi: map[string]time.Time{}}
		s.exe, _ = os.Executable()
		if err := caricaJSON(FileConfigurazione(), &s.conf); err != nil {
			log.Printf("configurazione mancante: %v", err)
		}
		_ = caricaJSON(FileStato(), s.stato)
		s.stato.TogliSistema()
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
	var ultimoStato, ultimaNovita, ultimoSalvataggio, ultimoControllo time.Time
	avvio := time.Now()
	s.mu.Lock()
	s.avviato = avvio
	s.mu.Unlock()
	log.Printf("servizio avviato, versione %s, server %q, collegato %v", Versione, s.conf.Server, s.conf.Token != "")
	rimuoviVecchio() // pulisce il programma sostituito da un aggiornamento precedente
	// Sorveglianza: se il ciclo resta fermo (una chiamata di sistema che non torna), il processo
	// esce in modo non pulito e il Gestore servizi lo riavvia dopo 2 secondi.
	var battitoVisto atomic.Int64
	battitoVisto.Store(time.Now().UnixNano())
	go func() {
		for range time.Tick(30 * time.Second) {
			if fermo := time.Since(time.Unix(0, battitoVisto.Load())); fermo > 3*time.Minute {
				log.Printf("ciclo fermo da %s: riavvio del servizio\n%s", fermo.Round(time.Second), tuttiGliStack())
				os.Exit(2)
			}
		}
	}()
	for {
		select {
		case <-fermati:
			_ = s.stato.Salva(FileStato())
			return
		case adesso := <-battito.C:
			battitoVisto.Store(adesso.UnixNano())
			s.conta(adesso)
			// All'avvio non si blocca nulla finché non si aggiornano le regole dal server, così
			// una regola vecchia (per esempio la fascia notturna di ieri) non chiude la sessione.
			// Se il server non risponde per 3 minuti, si torna alle ultime regole conosciute.
			if s.pronto || adesso.Sub(avvio) > 3*time.Minute {
				s.applica(adesso)
			}
			s.agente()
			s.spegnimento(adesso)
			if s.conf.Token != "" && adesso.Sub(ultimaNovita) >= 15*time.Second {
				ultimaNovita = adesso
				v, err := s.api.Novita()
				s.esitoServer("novità", err)
				if err == nil {
					s.pronto = true
					if v != versione {
						r, err := s.api.Regole()
						s.esitoServer("regole", err)
						if err == nil {
							s.stato.Aggiorna(r)
							versione = v
						}
					}
				}
			}
			if s.conf.Token == "" {
				s.pronto = true // non collegato: valgono subito le impostazioni locali
			}
			// Controllo degli aggiornamenti: 30 secondi dopo l'avvio, poi ogni 6 ore.
			if s.conf.Token != "" && (ultimoControllo.IsZero() && adesso.Sub(avvio) > 30*time.Second || adesso.Sub(ultimoControllo) > 6*time.Hour) {
				ultimoControllo = adesso
				go s.controllaAggiornamenti()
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
	s.mu.Lock()
	agg := s.aggDisp
	s.mu.Unlock()
	r, err := s.api.Stato(uso, s.protezioni(), app, agg)
	s.esitoServer("stato", err)
	if err != nil {
		return
	}
	if app != nil {
		s.stato.AppConfermate(len(s.stato.Nomi))
	}
	s.stato.Aggiorna(r)
	// Il genitore ha autorizzato proprio la versione che abbiamo pronta e verificata: si installa.
	if agg != nil && r.AggiornamentoAutorizzato == agg.Versione {
		s.installaAggiornamento(agg)
	}
}

// controllaAggiornamenti cerca una nuova versione firmata; se la trova, la tiene pronta e il
// prossimo invio di stato la segnala al server, che avvisa il genitore (ADR-0034).
func (s *servizio) controllaAggiornamenti() {
	s.mu.Lock()
	gia := s.aggDisp
	s.mu.Unlock()
	nuovo := CartellaProgramma() + `\eduwisp-figlio.exe.nuovo`
	agg, err := Controlla(nuovo)
	if err != nil {
		log.Printf("controllo aggiornamenti: %v", err)
		return
	}
	if agg == nil {
		return
	}
	if gia != nil && gia.Versione == agg.Versione {
		return // gia pronto
	}
	log.Printf("aggiornamento %s scaricato e verificato, in attesa del genitore", agg.Versione)
	s.mu.Lock()
	s.aggDisp = agg
	s.mu.Unlock()
	s.invia() // segnala subito al genitore senza aspettare il prossimo ciclo
}

// protezioni: il servizio risponde; l'agente c'è se nessuno è davanti al PC o se si è fatto sentire.
func (s *servizio) protezioni() map[string]bool {
	sess := SessioneConsole()
	// Un amministratore può creare account e fermare il controllo: il genitore riceve un avviso.
	if sess != nessunaSessione && SessioneAttiva(sess) {
		if admin, err := AmministratoreNellaSessione(sess); err == nil {
			standard := !admin
			s.mu.Lock()
			s.accountStandard = &standard
			s.mu.Unlock()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	agente := sess == nessunaSessione || !SessioneAttiva(sess) || time.Since(s.ultima) < 30*time.Second
	// Accesso, uscita, spegnimento e aggiornamento lasciano la sessione senza icona per qualche
	// secondo: non è una protezione spenta. Lo diventa solo se manca per più di 90 secondi.
	switch {
	case agente:
		s.agenteAssenteDal = time.Time{}
	case s.agenteAssenteDal.IsZero():
		s.agenteAssenteDal = time.Now()
		agente = true
	default:
		agente = time.Since(s.agenteAssenteDal) < 90*time.Second
	}
	p := map[string]bool{"service": true, "agent": agente}
	if s.accountStandard != nil {
		p["standard_account"] = *s.accountStandard
	}
	return p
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
	if DiSistema(percorso, CartellaWindows()) {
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

// spegnimento: il genitore ha chiesto di spegnere il PC; prima si avvisa chi lo usa di salvare.
func (s *servizio) spegnimento(adesso time.Time) {
	alle, fatto := s.stato.Spegni()
	azione, t := Spegnimento(alle, fatto, adesso)
	switch azione {
	case SpegniAvvisa:
		sess := SessioneConsole()
		if sess == nessunaSessione || !SessioneAttiva(sess) {
			return
		}
		manca := t.Sub(adesso)
		chiave := "spegni:" + alle
		if manca <= 70*time.Second {
			chiave = "spegni-ultimo:" + alle
		}
		if s.avvisa(chiave, 24*time.Hour) {
			minuti := int((manca + 59*time.Second) / time.Minute)
			testo := fmt.Sprintf("Il genitore ha chiesto di spegnere il computer alle %s (tra %d minuti).\n\nSalva subito quello che hai aperto: quello che non è salvato andrà perso.", t.Local().Format("15:04"), minuti)
			go Messaggio(sess, "EduWISP", testo, false, 60)
		}
	case SpegniOra:
		s.stato.SegnaSpento(alle)
		_ = s.stato.Salva(FileStato())
		log.Printf("spegnimento chiesto dal genitore per le %s", t.Local().Format("15:04"))
		if err := exec.Command("shutdown.exe", "/s", "/f", "/t", "0", "/c", "Spegnimento chiesto dal genitore (EduWISP)").Run(); err != nil {
			log.Printf("spegnimento non riuscito: %v", err)
		}
	case SpegniScaduto:
		s.stato.SegnaSpento(alle)
	}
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
	// Un componente di Windows non si chiude mai: alcuni sono critici (csrss.exe).
	if err != nil || DiSistema(percorso, CartellaWindows()) {
		return
	}
	p := Programma(percorso)
	m := Valuta(p, &r, uso, adesso)
	if m == Libero {
		s.preparaPreavviso(p, &r, uso, adesso)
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

// preparaPreavviso: a 2 minuti dal blocco l'icona mostra un fumetto (lo legge dal riepilogo).
// Il blocco poi arriva puntuale: applica gira ogni 2 secondi.
func (s *servizio) preparaPreavviso(p string, r *Regole, uso map[string]int64, adesso time.Time) {
	var pv *Preavviso
	if sec, m, ok := PrimaDelBlocco(p, r, uso, adesso); ok && sec <= SecondiPreavviso {
		pv = NuovoPreavviso(p, NomeLeggibile(p), sec, m)
	}
	s.mu.Lock()
	s.preavviso = pv
	s.mu.Unlock()
}

// fermaTutto avvisa il figlio e torna alla schermata di accesso; a tempo finito propone di chiedere altri minuti.
func (s *servizio) fermaTutto(sess uint32, m Motivo) {
	if (m == LimiteGiornaliero || m == LimiteDispositivo) && s.conf.Token != "" && s.avvisa("extra", 10*time.Minute) {
		if Messaggio(sess, "EduWISP", m.Testo()+"\n\nVuoi chiedere 15 minuti in più al genitore?", true, 30) {
			if err := s.api.TempoExtra(15, "Dal computer", "", ""); err == nil {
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
	// Il canale si chiude una volta sola, con f.Close: chiuderlo anche a mano lasciava a Go una
	// seconda chiusura (alla pulizia della memoria) che poteva colpire un canale nuovo con lo
	// stesso numero, e la sua risposta andava persa («I/O operation aborted», EOF).
	f := os.NewFile(uintptr(h), "canale")
	defer func() {
		ScollegaCanale(h)
		_ = f.Close()
	}()
	pid := ClienteDelCanale(h)
	percorso, err := PercorsoDi(pid)
	nostro := err == nil && strings.EqualFold(percorso, s.exe)
	sess, _ := SessioneDi(pid)
	riga, err := bufio.NewReaderSize(f, 4096).ReadString('\n')
	if err != nil {
		return
	}
	var m Segnalazione
	if json.Unmarshal([]byte(riga), &m) != nil {
		return
	}
	// Un altro programma (il nuovo eseguibile lanciato a mano) può solo chiedere la diagnosi o proporre un aggiornamento,
	// che si installa dopo la verifica della firma e l'autorizzazione del genitore.
	if !nostro && m.Tipo != "aggiorna" && m.Tipo != "diagnosi" {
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
	case "riepilogo":
		adesso := time.Now()
		uso, r := s.stato.Fotografia(adesso)
		rp := FaiRiepilogo(uso, s.stato.NomiNoti(), r, adesso)
		rp.Collegato = s.conf.Token != ""
		s.mu.Lock()
		rp.Preavviso = s.preavviso
		s.mu.Unlock()
		risposta.Riepilogo = &rp
	case "chiedi":
		risposta = s.chiedi(m.Richiesta)
	case "aggiorna":
		risposta = s.aggiornaAMano(m.File)
	case "diagnosi":
		d := s.diagnosi()
		risposta.Diagnosi = &d
	}
	b, _ := json.Marshal(risposta)
	_, _ = f.Write(append(b, '\n'))
}

// aggiornaAMano: qualcuno ha lanciato a mano una versione nuova. Si installa come gli aggiornamenti
// automatici: firma verificata e poi solo dopo «Autorizza» (con PIN o impronta) nell'app Genitore.
func (s *servizio) aggiornaAMano(file string) Risposta {
	if s.conf.Token == "" {
		return Risposta{Messaggio: "Questo computer non è collegato a un genitore."}
	}
	if file == "" || !strings.EqualFold(filepath.Ext(file), ".exe") {
		return Risposta{Messaggio: "File non valido."}
	}
	if !s.avvisa("aggiorna-a-mano", 30*time.Second) {
		return Risposta{Messaggio: "Aspetta qualche secondo prima di riprovare."}
	}
	in, err := os.Open(file)
	if err != nil {
		return Risposta{Messaggio: "Non riesco a leggere il file: " + err.Error()}
	}
	dati, err := io.ReadAll(io.LimitReader(in, 64<<20))
	in.Close()
	if err != nil {
		return Risposta{Messaggio: "Non riesco a leggere il file: " + err.Error()}
	}
	versione, err := VerificaFile(dati)
	if err != nil {
		log.Printf("aggiornamento a mano rifiutato: %v", err)
		return Risposta{Messaggio: err.Error()}
	}
	nuovo := CartellaProgramma() + `\eduwisp-figlio.exe.nuovo`
	if err := os.WriteFile(nuovo, dati, 0o755); err != nil {
		return Risposta{Messaggio: "Non riesco a preparare l'aggiornamento: " + err.Error()}
	}
	log.Printf("aggiornamento a mano %s verificato, in attesa del genitore", versione)
	s.mu.Lock()
	s.aggDisp = &Aggiornamento{Versione: versione, File: nuovo}
	s.mu.Unlock()
	go s.invia()
	return Risposta{Ok: true, Messaggio: "Versione " + versione + " verificata. Si installa quando il genitore tocca «Autorizza» nell'app EduWISP Genitore (con PIN o impronta)."}
}

// AggiornaAMano: comando «eduwisp-figlio aggiorna [FILE]», anche senza essere amministratore.
func AggiornaAMano(file string) error {
	msg, err := PropostaAggiornamento(file)
	if err != nil {
		return err
	}
	fmt.Println(msg)
	return nil
}

// PropostaAggiornamento passa al servizio il programma [file] (vuoto: questo stesso) da verificare.
func PropostaAggiornamento(file string) (string, error) {
	if file == "" {
		var err error
		if file, err = os.Executable(); err != nil {
			return "", err
		}
	}
	if a, err := filepath.Abs(file); err == nil {
		file = a
	}
	r, err := parla(Segnalazione{Tipo: "aggiorna", File: file})
	if err != nil {
		return "", err
	}
	if !r.Ok {
		return "", errors.New(r.Messaggio)
	}
	return r.Messaggio, nil
}

// chiedi: il figlio chiede dalla finestra dell'icona minuti in più, per il PC o per un programma.
func (s *servizio) chiedi(q *Richiesta) Risposta {
	if q == nil || !q.Valida() {
		return Risposta{Messaggio: "Richiesta non valida."}
	}
	if s.conf.Token == "" {
		return Risposta{Messaggio: "Questo computer non è collegato a un genitore."}
	}
	if !s.avvisa("chiedi", 15*time.Second) {
		return Risposta{Messaggio: "Aspetta qualche secondo prima di chiedere di nuovo."}
	}
	if err := s.api.TempoExtra(q.Minuti, q.Nota, q.Pacchetto, q.Nome); err != nil {
		var e *ErroreApi
		if errors.As(err, &e) && e.Codice < 500 {
			return Risposta{Messaggio: e.Messaggio}
		}
		return Risposta{Messaggio: "Non riesco a contattare il server: riprova tra poco."}
	}
	return Risposta{Ok: true, Messaggio: "Richiesta inviata: il genitore la vede nell'app EduWISP Genitore."}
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
	go func() {
		if err := AvviaIcona(); err != nil {
			log.Printf("icona non disponibile: %v", err)
		}
	}()
	for {
		pid := PrimoPiano()
		// La finestra di EduWISP non si segnala: non conta come uso e non va chiusa.
		if pid != 0 && !icona.Load().NostraFinestra(pid) {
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

// installaAggiornamento sostituisce il programma con la versione verificata e autorizzata, poi esce:
// il Gestore servizi di Windows (azione di ripristino) riavvia subito la nuova versione.
func (s *servizio) installaAggiornamento(agg *Aggiornamento) {
	attuale := CartellaProgramma() + `\eduwisp-figlio.exe`
	vecchio := attuale + ".vecchio"
	_ = os.Remove(vecchio)
	// Windows permette di rinominare un eseguibile in uso: lo spostiamo e mettiamo il nuovo al suo posto.
	if err := os.Rename(attuale, vecchio); err != nil {
		log.Printf("aggiornamento: impossibile spostare il vecchio programma: %v", err)
		return
	}
	if err := os.Rename(agg.File, attuale); err != nil {
		log.Printf("aggiornamento: impossibile mettere il nuovo programma: %v", err)
		_ = os.Rename(vecchio, attuale) // torna indietro
		return
	}
	log.Printf("aggiornamento a %s installato, riavvio del servizio", agg.Versione)
	_ = s.stato.Salva(FileStato())
	os.Exit(1) // uscita non pulita: il Gestore servizi riavvia la nuova versione
}

// rimuoviVecchio cancella il programma lasciato da un aggiornamento precedente.
func rimuoviVecchio() {
	_ = os.Remove(CartellaProgramma() + `\eduwisp-figlio.exe.vecchio`)
}
