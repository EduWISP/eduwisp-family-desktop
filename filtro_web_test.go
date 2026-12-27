// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build windows || linux || darwin

package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"math/big"
	"net"
	"slices"
	"sync"
	"testing"
	"time"
)

// Vettore di prova del server (eduwisp-family, test_bloom_senza_falsi_negativi_e_formato_fisso).
func TestBloomVettoreDelServer(t *testing.T) {
	bit, _ := hex.DecodeString("6ffce046")
	b, err := NuovoBloom(bit, 32, 7)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"esempio.it", "scuola.example", "famiglia.example"} {
		if !b.Contiene(n) {
			t.Errorf("%s doveva esserci", n)
		}
	}
	if _, err := NuovoBloom(bit, 40, 7); err == nil {
		t.Error("dimensione sbagliata accettata")
	}
}

// Con m grande gli indici devono essere quelli dell'aritmetica esatta del server (niente overflow).
func TestBloomIndiciComeIlServer(t *testing.T) {
	const m, k = 66_000_000, 10
	bit := make([]byte, m/8)
	nomi := []string{"pornhub.com", "esempio.it", "a.b.c.d.example"}
	for _, n := range nomi {
		h := sha256.Sum256([]byte(n))
		h1 := new(big.Int).SetUint64(binary.BigEndian.Uint64(h[0:8]))
		h2 := new(big.Int).SetUint64(binary.BigEndian.Uint64(h[8:16]))
		for i := 0; i < k; i++ {
			j := new(big.Int).Mul(h2, big.NewInt(int64(i)))
			j.Add(j, h1).Mod(j, big.NewInt(m))
			x := j.Uint64()
			bit[x>>3] |= 1 << (x & 7)
		}
	}
	b, _ := NuovoBloom(bit, m, k)
	for _, n := range nomi {
		if !b.Contiene(n) {
			t.Errorf("%s doveva esserci", n)
		}
	}
	if b.Contiene("wikipedia.org") {
		t.Error("wikipedia.org non doveva esserci")
	}
}

func bloomDi(nomi ...string) *Bloom {
	const m, k = 4096, 5
	bit := make([]byte, m/8)
	for _, n := range nomi {
		h := sha256.Sum256([]byte(n))
		a, c := binary.BigEndian.Uint64(h[0:8])%m, binary.BigEndian.Uint64(h[8:16])%m
		for i := uint64(0); i < k; i++ {
			j := (a + (i*c)%m) % m
			bit[j>>3] |= 1 << (j & 7)
		}
	}
	b, _ := NuovoBloom(bit, m, k)
	return b
}

func filtroDiProva() (*FiltroWeb, map[string]*Bloom) {
	return &FiltroWeb{
			Attivo:        true,
			Categorie:     []string{"adulti"},
			NomiCategorie: map[string]string{"adulti": "contenuti per adulti"},
			Consentiti:    []string{"buono.adulti.example"},
			Bloccati:      []string{"gioco.example"},
			RicercaSicura: []RicercaSicura{{Nomi: []string{"www.google.com"}, Verso: "forcesafesearch.google.com"}},
			DohSpento:     []string{"use-application-dns.net"},
		}, map[string]*Bloom{
			"adulti": bloomDi("adulti.example"),
			"doh":    bloomDi("dns.example"),
		}
}

func TestDecidiNellOrdine(t *testing.T) {
	f, l := filtroDiProva()
	casi := map[string]Decisione{
		"use-application-dns.net.": {Esito: inesistente},
		"WWW.Google.com":           {Esito: riscrivi, Verso: "forcesafesearch.google.com"},
		"buono.adulti.example":     {},
		"www.gioco.example":        {Esito: blocca, Categoria: categoriaGenitore},
		"video.adulti.example":     {Esito: blocca, Categoria: "adulti"},
		"dns.example":              {Esito: blocca, Categoria: categoriaDoh},
		"wikipedia.org":            {},
		"localhost":                {},
	}
	for n, atteso := range casi {
		if d := Decidi(n, f, l); d != atteso {
			t.Errorf("%s: %+v, atteso %+v", n, d, atteso)
		}
	}
	f.Attivo = false
	if d := Decidi("adulti.example", f, l); d.Esito != consenti {
		t.Error("filtro spento: doveva consentire")
	}
}

func TestDnsDomandaERisposte(t *testing.T) {
	q := richiestaDns(0x1234, "www.esempio.it", tipoA)
	d, ok := leggiDomanda(q)
	if !ok || d.id != 0x1234 || d.nome != "www.esempio.it" || d.tipo != tipoA {
		t.Fatalf("domanda letta male: %+v", d)
	}
	r := rispostaCodice(q, d, 3)
	if r[2]&0x80 == 0 || r[3]&0x0F != 3 || binary.BigEndian.Uint16(r[6:]) != 0 {
		t.Fatal("risposta «inesistente» sbagliata")
	}
	// Risposta del DNS per un altro nome: si riusano gli indirizzi sotto il nome chiesto.
	altro := rispostaIndirizzi(richiestaDns(9, "forcesafesearch.google.com", tipoA), domandaDns{id: 9, nome: "forcesafesearch.google.com", tipo: tipoA, fine: len(richiestaDns(9, "forcesafesearch.google.com", tipoA))},
		[]recordDns{{tipoA, 600, []byte{216, 239, 38, 120}}, {tipoAAAA, 600, make([]byte, 16)}})
	rec := indirizzi(altro)
	if len(rec) != 1 || net.IP(rec[0].dati).String() != "216.239.38.120" || rec[0].ttl != 300 {
		t.Fatalf("indirizzi letti male: %+v", rec)
	}
	finale := rispostaIndirizzi(q, d, rec)
	if n, _, _ := leggiNome(finale, 12); n != "www.esempio.it" || len(indirizzi(finale)) != 1 {
		t.Fatal("risposta riscritta sbagliata")
	}
	if _, ok := leggiDomanda([]byte{1, 2, 3}); ok {
		t.Error("messaggio troppo corto accettato")
	}
}

// DNS finto: risponde a ogni domanda A con 10.0.0.<lunghezza del nome>.
func dnsFinto(t *testing.T) string {
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	go func() {
		buf := make([]byte, 512)
		for {
			n, da, err := c.ReadFrom(buf)
			if err != nil {
				return
			}
			m := buf[:n]
			d, ok := leggiDomanda(m)
			if !ok {
				continue
			}
			_, _ = c.WriteTo(rispostaIndirizzi(m, d, []recordDns{{tipoA, 60, []byte{10, 0, 0, byte(len(d.nome))}}}), da)
		}
	}()
	return c.LocalAddr().String()
}

func TestRisolutoreCompleto(t *testing.T) {
	var mu sync.Mutex
	var segnalati []string
	f := NuovoFiltro(func(sito, categoria string) {
		mu.Lock()
		segnalati = append(segnalati, sito+" "+categoria)
		mu.Unlock()
	})
	f.regole, f.liste = filtroDiProva()
	f.server = []string{dnsFinto(t)}

	chiedi := func(nome string) []byte { return f.Risolvi(richiestaDns(7, nome, tipoA), false) }
	if r := chiedi("wikipedia.org"); r == nil || len(indirizzi(r)) != 1 || indirizzi(r)[0].dati[3] != byte(len("wikipedia.org")) {
		t.Fatal("nome consentito non inoltrato")
	}
	for i := 0; i < 3; i++ {
		if r := chiedi("video.adulti.example"); r == nil || r[3]&0x0F != 3 {
			t.Fatal("sito per adulti non bloccato")
		}
	}
	if r := chiedi("dns.example"); r[3]&0x0F != 3 {
		t.Fatal("DNS cifrato non bloccato")
	}
	r := chiedi("www.google.com")
	if a := indirizzi(r); len(a) != 1 || a[0].dati[3] != byte(len("forcesafesearch.google.com")) {
		t.Fatal("ricerca sicura non applicata")
	}
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	// Un solo avviso per sito (al massimo uno all'ora), niente per il DNS cifrato.
	if len(segnalati) != 1 || segnalati[0] != "video.adulti.example adulti" {
		t.Fatalf("segnalazioni: %v", segnalati)
	}
	if rec := f.Recenti(time.Now()); len(rec) != 1 || rec[0].Sito != "video.adulti.example" {
		t.Fatalf("recenti: %+v", rec)
	}
	if f.NomeCategoria("adulti") != "contenuti per adulti" || f.NomeCategoria(categoriaGenitore) != "scelto dal genitore" {
		t.Error("nome della categoria sbagliato")
	}
}

func TestRichiestaDiUnSito(t *testing.T) {
	for sito, valida := range map[string]bool{"gioco.example": true, "senzapunto": false, "a b.example": false, "x.example/percorso": false} {
		if (&Richiesta{Sito: sito}).Valida() != valida {
			t.Errorf("%s: valida doveva essere %v", sito, valida)
		}
	}
	if (&Richiesta{Sito: "gioco.example", Minuti: 30}).Valida() {
		t.Error("sito con minuti accettato")
	}
}

func TestAvvisoSitoBloccato(t *testing.T) {
	adesso := time.Now()
	var a Avvisi
	rp := &Riepilogo{SitiBloccati: []SitoBloccato{{"vecchio.example", "violenza", adesso.Add(-time.Hour).UTC().Format(time.RFC3339)}}}
	if _, _, ok := a.Prossimo(rp, adesso); ok {
		t.Error("un blocco vecchio non va mostrato")
	}
	rp.SitiBloccati = append([]SitoBloccato{{"gioco.example", "gioco d'azzardo", adesso.UTC().Format(time.RFC3339)}}, rp.SitiBloccati...)
	if titolo, testo, ok := a.Prossimo(rp, adesso); !ok || titolo != "Sito bloccato" || testo == "" {
		t.Error("blocco nuovo non mostrato")
	}
	if _, _, ok := a.Prossimo(rp, adesso); ok {
		t.Error("lo stesso blocco mostrato due volte")
	}
}

func TestPubblicitaSilenziosa(t *testing.T) {
	f, l := filtroDiProva()
	f.Categorie = []string{"pubblicita", "adulti"}
	f.Silenziose = []string{"pubblicita"}
	l["pubblicita"] = bloomDi("adulti.example", "annunci.example")
	// Un sito anche in un'altra categoria: vale quella, con l'avviso.
	if d := Decidi("adulti.example", f, l); d.Categoria != "adulti" {
		t.Errorf("atteso adulti, ottenuto %+v", d)
	}
	if d := Decidi("x.annunci.example", f, l); d.Esito != blocca || d.Categoria != "pubblicita" {
		t.Errorf("pubblicità non bloccata: %+v", d)
	}
	segnalati := 0
	filtro := NuovoFiltro(func(string, string) { segnalati++ })
	filtro.regole = f
	filtro.bloccato("annunci.example", "pubblicita")
	filtro.bloccato("adulti.example", "adulti")
	time.Sleep(50 * time.Millisecond)
	if len(filtro.recenti) != 1 || filtro.recenti[0].Sito != "adulti.example" {
		t.Errorf("la pubblicità non va mostrata al figlio: %+v", filtro.recenti)
	}
	if !slices.Contains(funzioniApp, "pubblicita") {
		t.Error("l'app deve dichiarare il blocco della pubblicità")
	}
}
