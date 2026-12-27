// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build windows || linux || darwin

package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Filtro web per età (ADR-0042): un piccolo risolutore DNS sul computer, nel servizio di sistema.
// Decide sui nomi dei siti con le regole del genitore e le liste per categoria scaricate dal server
// della famiglia; le richieste consentite vanno al DNS della rete. Il server non vede la
// navigazione: riceve solo il nome di un sito bloccato.

// InfoLista: versione e dimensioni del filtro di Bloom di una categoria.
type InfoLista struct {
	Versione string `json:"versione"`
	Bit      uint64 `json:"bit"`
	Funzioni int    `json:"funzioni"`
}

type RicercaSicura struct {
	Nomi  []string `json:"nomi"`
	Verso string   `json:"verso"`
}

// FiltroWeb: la parte `filtro_web` delle regole.
type FiltroWeb struct {
	Attivo        bool                 `json:"attivo"`
	Fascia        string               `json:"fascia"`
	Categorie     []string             `json:"categorie"`
	NomiCategorie map[string]string    `json:"nomi_categorie"`
	Consentiti    []string             `json:"consentiti"`
	Bloccati      []string             `json:"bloccati"`
	Liste         map[string]InfoLista `json:"liste"`
	RicercaSicura []RicercaSicura      `json:"ricerca_sicura"`
	DohSpento     []string             `json:"doh_spento"`
	// Silenziose: categorie senza avviso al figlio e senza tentativi al server (la pubblicità).
	Silenziose []string `json:"silenziose"`
}

// funzioniApp: funzioni che questa app sa applicare, dichiarate al server con lo stato
// (ADR-0042). Fuori dai negozi di app il blocco della pubblicità c'è sempre.
var funzioniApp = []string{"pubblicita"}

const (
	categoriaDoh      = "doh"
	categoriaGenitore = "genitore"
)

// Bloom: stesso formato del server (eduwisp_family/filtro_web.py): sha256 del nome, h1 e h2 dai
// primi 16 byte (big endian), indice i = (h1 + i·h2) mod m, bit j nel byte j>>3, bit j&7.
type Bloom struct {
	bit []byte
	m   uint64
	k   int
}

func NuovoBloom(bit []byte, m uint64, k int) (*Bloom, error) {
	if m == 0 || k <= 0 || uint64(len(bit))*8 != m {
		return nil, errors.New("filtro di Bloom non valido")
	}
	return &Bloom{bit, m, k}, nil
}

func (b *Bloom) Contiene(nome string) bool {
	h := sha256.Sum256([]byte(nome))
	a := binary.BigEndian.Uint64(h[0:8]) % b.m
	c := binary.BigEndian.Uint64(h[8:16]) % b.m
	for i := 0; i < b.k; i++ {
		j := (a + (uint64(i)*c)%b.m) % b.m
		if b.bit[j>>3]&(1<<(j&7)) == 0 {
			return false
		}
	}
	return true
}

func normalizzaNome(n string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(n), "."))
}

// dominiDi: a.b.esempio.it → a.b.esempio.it, b.esempio.it, esempio.it.
func dominiDi(nome string) []string {
	parti := strings.Split(nome, ".")
	var d []string
	for i := 0; i < len(parti)-1; i++ {
		d = append(d, strings.Join(parti[i:], "."))
	}
	return d
}

type esito int

const (
	consenti esito = iota
	blocca
	riscrivi
	inesistente
)

type Decisione struct {
	Esito     esito
	Categoria string // per blocca
	Verso     string // per riscrivi
}

// Decidi, nello stesso ordine dell'app Android: DNS cifrato spento, ricerca sicura, siti consentiti
// e bloccati dal genitore, liste per categoria (anche sui domini da cui il nome dipende).
func Decidi(nome string, f *FiltroWeb, liste map[string]*Bloom) Decisione {
	if f == nil || !f.Attivo {
		return Decisione{}
	}
	n := normalizzaNome(nome)
	if n == "" || !strings.Contains(n, ".") {
		return Decisione{}
	}
	if slices.Contains(f.DohSpento, n) {
		return Decisione{Esito: inesistente}
	}
	for _, r := range f.RicercaSicura {
		if slices.Contains(r.Nomi, n) {
			return Decisione{Esito: riscrivi, Verso: r.Verso}
		}
	}
	domini := dominiDi(n)
	for _, d := range domini {
		if slices.Contains(f.Consentiti, d) {
			return Decisione{}
		}
	}
	for _, d := range domini {
		if slices.Contains(f.Bloccati, d) {
			return Decisione{Esito: blocca, Categoria: categoriaGenitore}
		}
	}
	// Le categorie silenziose per ultime: se un sito è anche in un'altra, il figlio lo sa.
	categorie := slices.Clone(f.Categorie)
	slices.SortStableFunc(categorie, func(a, b string) int {
		as, bs := slices.Contains(f.Silenziose, a), slices.Contains(f.Silenziose, b)
		switch {
		case as == bs:
			return 0
		case as:
			return 1
		default:
			return -1
		}
	})
	for _, c := range append(categorie, categoriaDoh) {
		b := liste[c]
		if b == nil {
			continue
		}
		for _, d := range domini {
			if b.Contiene(d) {
				return Decisione{Esito: blocca, Categoria: c}
			}
		}
	}
	return Decisione{}
}

// SitoBloccato: mostrato al figlio nella finestra di EduWISP, con «Chiedi di aprirlo».
type SitoBloccato struct {
	Sito      string `json:"sito"`
	Categoria string `json:"categoria"`
	Il        string `json:"il"`
}

// Filtro: il risolutore e il suo stato nel servizio.
type Filtro struct {
	mu        sync.RWMutex
	regole    *FiltroWeb
	liste     map[string]*Bloom
	versioni  map[string]string
	server    []string // DNS della rete a cui inoltrare
	udp       []net.PacketConn
	tcp       []net.Listener
	sistema   bool  // DNS del sistema puntato sul risolutore
	errore    error // ultimo errore nell'applicare il filtro
	recenti   []SitoBloccato
	segnalati map[string]time.Time
	// segnala manda al server un tentativo bloccato (al massimo una volta all'ora per sito).
	segnala func(sito, categoria string)
	// ultimoSistema: quando si è controllato il DNS del sistema (le reti cambiano).
	ultimoSistema time.Time
}

func NuovoFiltro(segnala func(sito, categoria string)) *Filtro {
	return &Filtro{liste: map[string]*Bloom{}, versioni: map[string]string{}, segnalati: map[string]time.Time{}, segnala: segnala}
}

func cartellaFiltro() string { return filepath.Join(CartellaDati(), "filtro-web") }

// Attivo: il genitore vuole il filtro su questo dispositivo.
func (f *Filtro) Attivo() bool {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.regole != nil && f.regole.Attivo
}

// Funziona: risolutore in ascolto e DNS del sistema puntato su di lui (protezione `web_filter`).
func (f *Filtro) Funziona() bool {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return len(f.udp) > 0 && f.sistema
}

// Recenti: gli ultimi siti bloccati (al più 10, delle ultime 24 ore).
func (f *Filtro) Recenti(adesso time.Time) []SitoBloccato {
	f.mu.RLock()
	defer f.mu.RUnlock()
	var r []SitoBloccato
	for _, s := range f.recenti {
		if t, err := time.Parse(time.RFC3339, s.Il); err == nil && adesso.Sub(t) < 24*time.Hour {
			r = append(r, s)
		}
	}
	return r
}

// Allinea mette il filtro d'accordo con le regole: liste, risolutore, DNS del sistema e
// impostazioni dei browser. Si chiama a ogni aggiornamento delle regole e ogni minuto.
func (f *Filtro) Allinea(fw *FiltroWeb, scarica func(categoria, dest string) error, adesso time.Time) {
	f.mu.Lock()
	f.regole = fw
	f.mu.Unlock()
	if fw == nil || !fw.Attivo {
		f.Spegni()
		return
	}
	f.aggiornaListe(fw, scarica)
	if err := f.ascolta(); err != nil {
		f.segnaErrore(err)
		return
	}
	f.mu.RLock()
	controlla := !f.sistema || adesso.Sub(f.ultimoSistema) >= ogniControlloDns
	f.mu.RUnlock()
	if !controlla {
		return
	}
	server := dnsDellaRete()
	err := applicaDnsSistema()
	politicheBrowser(true)
	f.mu.Lock()
	if len(server) > 0 {
		f.server = server
	}
	f.sistema = err == nil
	f.ultimoSistema = adesso
	f.mu.Unlock()
	f.segnaErrore(err)
}

func (f *Filtro) segnaErrore(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err != nil && (f.errore == nil || f.errore.Error() != err.Error()) {
		log.Printf("filtro web: %v", err)
	}
	f.errore = err
}

// Spegni: maggiorenne, filtro tolto dal genitore o disinstallazione. Tutto torna com'era.
func (f *Filtro) Spegni() {
	f.mu.Lock()
	acceso := len(f.udp) > 0 || f.sistema
	for _, c := range f.udp {
		_ = c.Close()
	}
	for _, l := range f.tcp {
		_ = l.Close()
	}
	f.udp, f.tcp, f.sistema = nil, nil, false
	f.mu.Unlock()
	if acceso || fileEsiste(fileDnsOriginali()) {
		togliDnsSistema()
		politicheBrowser(false)
		log.Printf("filtro web spento")
	}
}

func fileEsiste(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func fileDnsOriginali() string { return filepath.Join(cartellaFiltro(), "dns-originali.json") }

// aggiornaListe scarica le liste cambiate e carica in memoria quelle che servono.
func (f *Filtro) aggiornaListe(fw *FiltroWeb, scarica func(categoria, dest string) error) {
	_ = os.MkdirAll(cartellaFiltro(), 0o700)
	nuove := map[string]*Bloom{}
	versioni := map[string]string{}
	f.mu.RLock()
	for c, b := range f.liste {
		nuove[c], versioni[c] = b, f.versioni[c]
	}
	f.mu.RUnlock()
	for c, info := range fw.Liste {
		if !nomeCategoriaValido(c) || info.Bit == 0 || info.Bit > 1<<30 {
			continue
		}
		if versioni[c] == info.Versione && nuove[c] != nil {
			continue
		}
		file := filepath.Join(cartellaFiltro(), c+".bloom")
		fileVersione := file + ".versione"
		if v, _ := os.ReadFile(fileVersione); string(v) != info.Versione {
			if scarica == nil {
				continue
			}
			if err := scarica(c, file+".nuovo"); err != nil {
				log.Printf("filtro web: lista %s non scaricata: %v", c, err)
				continue
			}
			if st, err := os.Stat(file + ".nuovo"); err != nil || uint64(st.Size())*8 != info.Bit {
				_ = os.Remove(file + ".nuovo")
				log.Printf("filtro web: lista %s di dimensione sbagliata", c)
				continue
			}
			if err := os.Rename(file+".nuovo", file); err != nil {
				continue
			}
			_ = os.WriteFile(fileVersione, []byte(info.Versione), 0o600)
		}
		dati, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		b, err := NuovoBloom(dati, info.Bit, info.Funzioni)
		if err != nil {
			continue
		}
		nuove[c], versioni[c] = b, info.Versione
	}
	// Le categorie che non servono più si tolgono dalla memoria.
	for c := range nuove {
		if _, ok := fw.Liste[c]; !ok {
			delete(nuove, c)
			delete(versioni, c)
		}
	}
	f.mu.Lock()
	f.liste, f.versioni = nuove, versioni
	f.mu.Unlock()
}

func nomeCategoriaValido(c string) bool {
	if c == "" || len(c) > 32 {
		return false
	}
	for _, r := range c {
		if !(r >= 'a' && r <= 'z' || r == '_') {
			return false
		}
	}
	return true
}

// ascolta avvia il risolutore sugli indirizzi del sistema, se non è già in ascolto.
func (f *Filtro) ascolta() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.udp) > 0 {
		return nil
	}
	var errs []error
	for _, a := range indirizziFiltro() {
		c, err := net.ListenPacket("udp", a)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		l, err := net.Listen("tcp", a)
		if err != nil {
			_ = c.Close()
			errs = append(errs, err)
			continue
		}
		f.udp, f.tcp = append(f.udp, c), append(f.tcp, l)
		go f.serviUdp(c)
		go f.serviTcp(l)
	}
	if len(f.udp) == 0 {
		return errors.Join(append([]error{errors.New("risolutore non avviato")}, errs...)...)
	}
	return nil
}

func (f *Filtro) serviUdp(c net.PacketConn) {
	buf := make([]byte, 4096)
	for {
		n, da, err := c.ReadFrom(buf)
		if err != nil {
			return
		}
		m := append([]byte(nil), buf[:n]...)
		go func() {
			if r := f.Risolvi(m, false); r != nil {
				_, _ = c.WriteTo(r, da)
			}
		}()
	}
}

func (f *Filtro) serviTcp(l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go func() {
			defer c.Close()
			for {
				_ = c.SetDeadline(time.Now().Add(10 * time.Second))
				var lun [2]byte
				if _, err := io.ReadFull(c, lun[:]); err != nil {
					return
				}
				m := make([]byte, binary.BigEndian.Uint16(lun[:]))
				if _, err := io.ReadFull(c, m); err != nil {
					return
				}
				r := f.Risolvi(m, true)
				if r == nil {
					return
				}
				if _, err := c.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(r))), r...)); err != nil {
					return
				}
			}
		}()
	}
}

// Risolvi decide su una richiesta DNS e restituisce la risposta (nil = nessuna risposta).
func (f *Filtro) Risolvi(m []byte, tcp bool) []byte {
	d, ok := leggiDomanda(m)
	if !ok {
		return nil
	}
	f.mu.RLock()
	regole, liste := f.regole, f.liste
	f.mu.RUnlock()
	dec := Decidi(d.nome, regole, liste)
	switch dec.Esito {
	case inesistente:
		return rispostaCodice(m, d, 3)
	case blocca:
		f.bloccato(normalizzaNome(d.nome), dec.Categoria)
		return rispostaCodice(m, d, 3)
	case riscrivi:
		if d.tipo != tipoA && d.tipo != tipoAAAA {
			return rispostaCodice(m, d, 0)
		}
		r := f.inoltra(richiestaDns(d.id, dec.Verso, d.tipo), false)
		if r == nil {
			return rispostaCodice(m, d, 2)
		}
		return rispostaIndirizzi(m, d, indirizzi(r))
	}
	if r := f.inoltra(m, tcp); r != nil {
		return r
	}
	return rispostaCodice(m, d, 2) // il DNS della rete non risponde
}

// inoltra manda la richiesta al DNS della rete, uno dopo l'altro.
func (f *Filtro) inoltra(m []byte, tcp bool) []byte {
	f.mu.RLock()
	server := f.server
	f.mu.RUnlock()
	if len(server) == 0 {
		server = dnsDiRiserva
	}
	for _, s := range server {
		if r := chiediA(s, m, tcp); r != nil {
			return r
		}
	}
	return nil
}

var dnsDiRiserva = []string{"9.9.9.9", "149.112.112.112"}

func chiediA(server string, m []byte, tcp bool) []byte {
	ind := server
	if _, _, err := net.SplitHostPort(server); err != nil {
		ind = net.JoinHostPort(server, "53")
	}
	if !tcp {
		c, err := net.DialTimeout("udp", ind, 3*time.Second)
		if err != nil {
			return nil
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(4 * time.Second))
		if _, err := c.Write(m); err != nil {
			return nil
		}
		buf := make([]byte, 4096)
		n, err := c.Read(buf)
		if err != nil || n < 12 {
			return nil
		}
		if buf[2]&0x02 == 0 { // non troncata
			return buf[:n]
		}
	}
	c, err := net.DialTimeout("tcp", ind, 3*time.Second)
	if err != nil {
		return nil
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(m))), m...)); err != nil {
		return nil
	}
	var lun [2]byte
	if _, err := io.ReadFull(c, lun[:]); err != nil {
		return nil
	}
	r := make([]byte, binary.BigEndian.Uint16(lun[:]))
	if _, err := io.ReadFull(c, r); err != nil {
		return nil
	}
	return r
}

// bloccato ricorda il sito per la finestra del figlio e lo segnala al server (non il DNS cifrato:
// lo cercano i programmi da soli, il figlio non c'entra).
func (f *Filtro) bloccato(sito, categoria string) {
	if categoria == categoriaDoh {
		return
	}
	f.mu.RLock()
	silenziosa := f.regole != nil && slices.Contains(f.regole.Silenziose, categoria)
	f.mu.RUnlock()
	if silenziosa {
		return // pubblicità: niente avvisi né tentativi
	}
	adesso := time.Now()
	f.mu.Lock()
	nuovo := adesso.Sub(f.segnalati[sito]) >= time.Hour
	if nuovo {
		f.segnalati[sito] = adesso
		f.recenti = append([]SitoBloccato{{sito, categoria, adesso.UTC().Format(time.RFC3339)}},
			slices.DeleteFunc(f.recenti, func(s SitoBloccato) bool { return s.Sito == sito })...)
		if len(f.recenti) > 10 {
			f.recenti = f.recenti[:10]
		}
		if len(f.segnalati) > 1000 {
			f.segnalati = map[string]time.Time{sito: adesso}
		}
	}
	segnala := f.segnala
	f.mu.Unlock()
	if nuovo && segnala != nil {
		go segnala(sito, categoria)
	}
}

// NomeCategoria per il figlio: quello mandato dal server, o la chiave.
func (f *Filtro) NomeCategoria(c string) string {
	if c == categoriaGenitore {
		return "scelto dal genitore"
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	if f.regole != nil && f.regole.NomiCategorie[c] != "" {
		return f.regole.NomiCategorie[c]
	}
	return c
}

// salvaJSON e caricaJSON esistono già per configurazione e stato; qui un aiuto per le impostazioni
// originali del DNS, da rimettere quando il filtro si spegne.
func salvaOriginali(v any) error {
	if err := os.MkdirAll(cartellaFiltro(), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return os.WriteFile(fileDnsOriginali(), b, 0o600)
}
