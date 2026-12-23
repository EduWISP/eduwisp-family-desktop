// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

package main

import (
	"encoding/binary"
	"strings"
)

// Il minimo del formato DNS (RFC 1035) che serve al filtro web: leggere la domanda, rispondere
// «inesistente» e costruire una risposta con gli indirizzi di un altro nome (ricerca sicura).

const (
	tipoA     = 1
	tipoCNAME = 5
	tipoAAAA  = 28
)

type domandaDns struct {
	id     uint16
	nome   string
	tipo   uint16
	classe uint16
	fine   int // posizione dopo la domanda
}

type recordDns struct {
	tipo uint16
	ttl  uint32
	dati []byte
}

// leggiNome legge un nome a partire da p (con i puntatori di compressione) e restituisce il nome e
// la posizione dopo il nome nel messaggio.
func leggiNome(m []byte, p int) (string, int, bool) {
	var parti []string
	fine := -1
	for salti := 0; salti < 32; salti++ {
		if p >= len(m) {
			return "", 0, false
		}
		l := int(m[p])
		switch {
		case l == 0:
			if fine < 0 {
				fine = p + 1
			}
			return strings.Join(parti, "."), fine, true
		case l&0xC0 == 0xC0:
			if p+1 >= len(m) {
				return "", 0, false
			}
			if fine < 0 {
				fine = p + 2
			}
			p = int(binary.BigEndian.Uint16(m[p:]) & 0x3FFF)
		case l&0xC0 != 0:
			return "", 0, false
		default:
			if p+1+l > len(m) {
				return "", 0, false
			}
			parti = append(parti, string(m[p+1:p+1+l]))
			p += 1 + l
		}
	}
	return "", 0, false
}

// leggiDomanda: una richiesta con una sola domanda.
func leggiDomanda(m []byte) (domandaDns, bool) {
	if len(m) < 12 || m[2]&0x80 != 0 || binary.BigEndian.Uint16(m[4:]) != 1 {
		return domandaDns{}, false
	}
	nome, p, ok := leggiNome(m, 12)
	if !ok || p+4 > len(m) {
		return domandaDns{}, false
	}
	return domandaDns{
		id:     binary.BigEndian.Uint16(m),
		nome:   nome,
		tipo:   binary.BigEndian.Uint16(m[p:]),
		classe: binary.BigEndian.Uint16(m[p+2:]),
		fine:   p + 4,
	}, true
}

// intestazione: risposta con lo stesso id e la stessa domanda, codice [rcode] e [risposte] record.
func intestazione(m []byte, d domandaDns, rcode byte, risposte int) []byte {
	r := make([]byte, d.fine, d.fine+64)
	copy(r, m[:d.fine])
	r[2] = 0x80 | (m[2] & 0x79) // QR, stesso opcode e RD
	r[3] = 0x80 | rcode         // RA
	binary.BigEndian.PutUint16(r[4:], 1)
	binary.BigEndian.PutUint16(r[6:], uint16(risposte))
	binary.BigEndian.PutUint16(r[8:], 0)
	binary.BigEndian.PutUint16(r[10:], 0)
	return r
}

// rispostaCodice: per esempio 3 = il nome non esiste (sito bloccato).
func rispostaCodice(m []byte, d domandaDns, rcode byte) []byte { return intestazione(m, d, rcode, 0) }

func scriviNome(b []byte, nome string) []byte {
	for _, p := range strings.Split(strings.TrimSuffix(nome, "."), ".") {
		if p == "" || len(p) > 63 {
			continue
		}
		b = append(b, byte(len(p)))
		b = append(b, p...)
	}
	return append(b, 0)
}

// richiestaDns: una domanda nuova (per chiedere gli indirizzi del nome della ricerca sicura).
func richiestaDns(id uint16, nome string, tipo uint16) []byte {
	b := make([]byte, 12, 64)
	binary.BigEndian.PutUint16(b, id)
	b[2] = 0x01 // RD
	binary.BigEndian.PutUint16(b[4:], 1)
	b = scriviNome(b, nome)
	return binary.BigEndian.AppendUint16(binary.BigEndian.AppendUint16(b, tipo), 1)
}

// indirizzi: i record A e AAAA della risposta (seguendo i CNAME non serve: si prendono tutti).
func indirizzi(m []byte) []recordDns {
	if len(m) < 12 {
		return nil
	}
	qd, an := int(binary.BigEndian.Uint16(m[4:])), int(binary.BigEndian.Uint16(m[6:]))
	p := 12
	for i := 0; i < qd; i++ {
		_, q, ok := leggiNome(m, p)
		if !ok {
			return nil
		}
		p = q + 4
	}
	var r []recordDns
	for i := 0; i < an; i++ {
		_, q, ok := leggiNome(m, p)
		if !ok || q+10 > len(m) {
			return r
		}
		tipo := binary.BigEndian.Uint16(m[q:])
		ttl := binary.BigEndian.Uint32(m[q+4:])
		l := int(binary.BigEndian.Uint16(m[q+8:]))
		if q+10+l > len(m) {
			return r
		}
		if tipo == tipoA && l == 4 || tipo == tipoAAAA && l == 16 {
			r = append(r, recordDns{tipo, ttl, append([]byte(nil), m[q+10:q+10+l]...)})
		}
		p = q + 10 + l
	}
	return r
}

// rispostaIndirizzi: il nome chiesto risponde con gli indirizzi di un altro nome.
func rispostaIndirizzi(m []byte, d domandaDns, record []recordDns) []byte {
	var scelti []recordDns
	for _, x := range record {
		if x.tipo == d.tipo {
			scelti = append(scelti, x)
		}
	}
	r := intestazione(m, d, 0, len(scelti))
	for _, x := range scelti {
		r = append(r, 0xC0, 12) // puntatore al nome della domanda
		r = binary.BigEndian.AppendUint16(r, x.tipo)
		r = binary.BigEndian.AppendUint16(r, 1)
		r = binary.BigEndian.AppendUint32(r, min(x.ttl, 300))
		r = binary.BigEndian.AppendUint16(r, uint16(len(x.dati)))
		r = append(r, x.dati...)
	}
	return r
}
