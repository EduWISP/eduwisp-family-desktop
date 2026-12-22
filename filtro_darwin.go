// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

package main

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Mac: il risolutore ascolta su 127.0.0.1. Il servizio (root) lo imposta come DNS di ogni servizio
// di rete con networksetup e ricorda quelli di prima. Un account Standard non può cambiarlo.
// Il DNS della rete a cui inoltrare si chiede alle interfacce (ipconfig getoption).

const ogniControlloDns = 2 * time.Minute

func indirizziFiltro() []string { return []string{"127.0.0.1:53"} }

func serviziDiRete() []string {
	out, err := exec.Command("networksetup", "-listallnetworkservices").Output()
	if err != nil {
		return nil
	}
	var s []string
	for i, r := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		r = strings.TrimSpace(r)
		if i == 0 || r == "" || strings.HasPrefix(r, "*") {
			continue // intestazione e servizi disattivati
		}
		s = append(s, r)
	}
	return s
}

func dnsDelServizio(servizio string) []string {
	out, _ := exec.Command("networksetup", "-getdnsservers", servizio).Output()
	var s []string
	for _, r := range strings.Fields(string(out)) {
		if net.ParseIP(r) != nil {
			s = append(s, r)
		}
	}
	return s
}

type servizioDns struct {
	Servizio string   `json:"servizio"`
	Statici  []string `json:"statici"`
}

func leggiOriginali() map[string]servizioDns {
	o := map[string]servizioDns{}
	var l []servizioDns
	if caricaJSON(fileDnsOriginali(), &l) == nil {
		for _, s := range l {
			o[s.Servizio] = s
		}
	}
	return o
}

func applicaDnsSistema() error {
	originali := leggiOriginali()
	var cambia []string
	for _, sv := range serviziDiRete() {
		attuali := dnsDelServizio(sv)
		if len(attuali) == 1 && attuali[0] == "127.0.0.1" {
			continue
		}
		if _, ok := originali[sv]; !ok {
			originali[sv] = servizioDns{sv, attuali}
		}
		cambia = append(cambia, sv)
	}
	if len(cambia) == 0 {
		return nil
	}
	var l []servizioDns
	for _, s := range originali {
		l = append(l, s)
	}
	if err := salvaOriginali(l); err != nil {
		return err
	}
	for _, sv := range cambia {
		if out, err := exec.Command("networksetup", "-setdnsservers", sv, "127.0.0.1").CombinedOutput(); err != nil {
			return errors.New("DNS di " + sv + ": " + strings.TrimSpace(string(out)))
		}
	}
	_ = exec.Command("dscacheutil", "-flushcache").Run()
	_ = exec.Command("killall", "-HUP", "mDNSResponder").Run()
	return nil
}

func togliDnsSistema() {
	originali := leggiOriginali()
	for _, sv := range serviziDiRete() {
		o, ok := originali[sv]
		attuali := dnsDelServizio(sv)
		switch {
		case ok && len(o.Statici) > 0:
			_ = exec.Command("networksetup", append([]string{"-setdnsservers", sv}, o.Statici...)...).Run()
		case ok || len(attuali) == 1 && attuali[0] == "127.0.0.1":
			_ = exec.Command("networksetup", "-setdnsservers", sv, "Empty").Run()
		}
	}
	_ = exec.Command("dscacheutil", "-flushcache").Run()
	_ = exec.Command("killall", "-HUP", "mDNSResponder").Run()
	_ = os.Remove(fileDnsOriginali())
}

// dnsDellaRete: il DNS dato dalla rete a ogni interfaccia, più quelli statici di prima del filtro.
func dnsDellaRete() []string {
	var s []string
	if out, err := exec.Command("ifconfig", "-l").Output(); err == nil {
		for _, i := range strings.Fields(string(out)) {
			if !strings.HasPrefix(i, "en") {
				continue
			}
			r, err := exec.Command("ipconfig", "getoption", i, "domain_name_server").Output()
			if ip := net.ParseIP(strings.TrimSpace(string(r))); err == nil && ip != nil && ip.To4() != nil && !ip.IsLoopback() && !contiene(s, ip.String()) {
				s = append(s, ip.String())
			}
		}
	}
	for _, o := range leggiOriginali() {
		for _, x := range o.Statici {
			if ip := net.ParseIP(x); ip != nil && ip.To4() != nil && !ip.IsLoopback() && !contiene(s, x) {
				s = append(s, x)
			}
		}
	}
	return s
}

// Firefox: file dei criteri nell'app, solo se non c'è già. Chrome, con 127.0.0.1 come DNS, non
// passa da solo al DNS cifrato; quello scelto a mano trova bloccati i nomi dei servizi DoH.
const (
	criteriFirefox     = "/Applications/Firefox.app/Contents/Resources/distribution/policies.json"
	segnoCriteriNostri = "eduwisp-filtro-web"
)

func politicheBrowser(attive bool) {
	if !fileEsiste("/Applications/Firefox.app") {
		return
	}
	b, err := os.ReadFile(criteriFirefox)
	switch {
	case attive && os.IsNotExist(err):
		if os.MkdirAll("/Applications/Firefox.app/Contents/Resources/distribution", 0o755) == nil {
			_ = os.WriteFile(criteriFirefox, []byte(`{"policies": {"DNSOverHTTPS": {"Enabled": false, "Locked": true}}, "comment": "`+segnoCriteriNostri+`"}`+"\n"), 0o644)
		}
	case !attive && err == nil && strings.Contains(string(b), segnoCriteriNostri):
		_ = os.Remove(criteriFirefox)
	}
}
