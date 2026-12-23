// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

package main

import (
	"bufio"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Linux: il risolutore ascolta su 127.0.2.53 (libero: systemd-resolved usa 127.0.0.53 e
// 127.0.0.54). Una tabella nftables manda lì le richieste DNS che escono dal computer, tranne
// quelle di root: così passano dal filtro anche quelle di systemd-resolved, e il risolutore
// (root) arriva al DNS della rete. Le richieste IPv6 e il DNS su TLS (853) degli altri utenti si
// rifiutano: i programmi ripiegano sull'IPv4, che passa dal filtro.

const (
	ascoltoLinux     = "127.0.2.53"
	tabellaFiltro    = "eduwisp_filtro"
	catenaIptables   = "EDUWISP_FILTRO"
	ogniControlloDns = time.Minute
)

func indirizziFiltro() []string { return []string{ascoltoLinux + ":53"} }

func regoleNft() string {
	return `table inet ` + tabellaFiltro + `
delete table inet ` + tabellaFiltro + `
table inet ` + tabellaFiltro + ` {
	chain uscita_nat {
		type nat hook output priority -100; policy accept;
		meta skuid != 0 ip daddr != 127.0.0.0/8 udp dport 53 dnat ip to ` + ascoltoLinux + `:53
		meta skuid != 0 ip daddr != 127.0.0.0/8 tcp dport 53 dnat ip to ` + ascoltoLinux + `:53
	}
	chain uscita {
		type filter hook output priority 0; policy accept;
		meta skuid != 0 ip6 daddr != ::1 udp dport 53 reject
		meta skuid != 0 ip6 daddr != ::1 tcp dport 53 reject
		meta skuid != 0 tcp dport 853 reject
	}
}
`
}

func comandoSistema(nome string) string {
	for _, d := range []string{"/usr/sbin/", "/sbin/", "/usr/bin/"} {
		if fileEsiste(d + nome) {
			return d + nome
		}
	}
	if p, err := exec.LookPath(nome); err == nil {
		return p
	}
	return ""
}

func applicaDnsSistema() error {
	if nft := comandoSistema("nft"); nft != "" {
		cmd := exec.Command(nft, "-f", "-")
		cmd.Stdin = strings.NewReader(regoleNft())
		if out, err := cmd.CombinedOutput(); err != nil {
			return errors.New("nftables: " + strings.TrimSpace(string(out)))
		}
		return nil
	}
	ipt, ip6t := comandoSistema("iptables"), comandoSistema("ip6tables")
	if ipt == "" {
		return errors.New("né nft né iptables: il filtro web non si può applicare")
	}
	togliIptables(ipt, ip6t)
	regole := [][]string{
		{ipt, "-t", "nat", "-N", catenaIptables},
		{ipt, "-t", "nat", "-A", catenaIptables, "-m", "owner", "--uid-owner", "0", "-j", "RETURN"},
		{ipt, "-t", "nat", "-A", catenaIptables, "-d", "127.0.0.0/8", "-j", "RETURN"},
		{ipt, "-t", "nat", "-A", catenaIptables, "-p", "udp", "--dport", "53", "-j", "DNAT", "--to-destination", ascoltoLinux + ":53"},
		{ipt, "-t", "nat", "-A", catenaIptables, "-p", "tcp", "--dport", "53", "-j", "DNAT", "--to-destination", ascoltoLinux + ":53"},
		{ipt, "-t", "nat", "-I", "OUTPUT", "-j", catenaIptables},
		{ipt, "-N", catenaIptables},
		{ipt, "-A", catenaIptables, "-m", "owner", "!", "--uid-owner", "0", "-p", "tcp", "--dport", "853", "-j", "REJECT"},
		{ipt, "-I", "OUTPUT", "-j", catenaIptables},
	}
	if ip6t != "" {
		regole = append(regole,
			[]string{ip6t, "-N", catenaIptables},
			[]string{ip6t, "-A", catenaIptables, "-m", "owner", "--uid-owner", "0", "-j", "RETURN"},
			[]string{ip6t, "-A", catenaIptables, "-d", "::1", "-j", "RETURN"},
			[]string{ip6t, "-A", catenaIptables, "-p", "udp", "--dport", "53", "-j", "REJECT"},
			[]string{ip6t, "-A", catenaIptables, "-p", "tcp", "--dport", "53", "-j", "REJECT"},
			[]string{ip6t, "-A", catenaIptables, "-p", "tcp", "--dport", "853", "-j", "REJECT"},
			[]string{ip6t, "-I", "OUTPUT", "-j", catenaIptables},
		)
	}
	for _, r := range regole {
		if out, err := exec.Command(r[0], r[1:]...).CombinedOutput(); err != nil {
			return errors.New("iptables: " + strings.TrimSpace(string(out)))
		}
	}
	return nil
}

func togliIptables(ipt, ip6t string) {
	for _, t := range []struct{ cmd, tab string }{{ipt, "nat"}, {ipt, "filter"}, {ip6t, "filter"}} {
		if t.cmd == "" {
			continue
		}
		for exec.Command(t.cmd, "-t", t.tab, "-D", "OUTPUT", "-j", catenaIptables).Run() == nil {
		}
		_ = exec.Command(t.cmd, "-t", t.tab, "-F", catenaIptables).Run()
		_ = exec.Command(t.cmd, "-t", t.tab, "-X", catenaIptables).Run()
	}
}

func togliDnsSistema() {
	if nft := comandoSistema("nft"); nft != "" {
		_ = exec.Command(nft, "delete", "table", "inet", tabellaFiltro).Run()
	}
	togliIptables(comandoSistema("iptables"), comandoSistema("ip6tables"))
	_ = os.Remove(fileDnsOriginali())
}

// dnsDellaRete: i server che systemd-resolved (o resolv.conf) usa per la rete.
func dnsDellaRete() []string {
	for _, f := range []string{"/run/systemd/resolve/resolv.conf", "/etc/resolv.conf"} {
		if s := serverDaResolvConf(f); len(s) > 0 {
			return s
		}
	}
	return nil
}

func serverDaResolvConf(file string) []string {
	fh, err := os.Open(file)
	if err != nil {
		return nil
	}
	defer fh.Close()
	var s []string
	sc := bufio.NewScanner(fh)
	for sc.Scan() {
		c := strings.Fields(sc.Text())
		if len(c) >= 2 && c[0] == "nameserver" {
			ip := net.ParseIP(strings.SplitN(c[1], "%", 2)[0])
			if ip != nil && ip.To4() != nil && !ip.IsLoopback() {
				s = append(s, ip.String())
			}
		}
	}
	return s
}

// Impostazioni dei browser: niente DNS cifrato, che aggirerebbe il filtro. Per Chrome, Chromium,
// Brave ed Edge un file di criteri gestiti nostro; per Firefox il file dei criteri solo se non
// c'è già (non tocchiamo quello di altri).
var criteriChromium = []string{
	"/etc/opt/chrome/policies/managed",
	"/etc/chromium/policies/managed",
	"/etc/chromium-browser/policies/managed",
	"/etc/brave/policies/managed",
	"/etc/opt/edge/policies/managed",
}

const (
	nomeCriteri        = "eduwisp-filtro-web.json"
	criteriFirefox     = "/etc/firefox/policies/policies.json"
	segnoCriteriNostri = "eduwisp-filtro-web"
)

func politicheBrowser(attive bool) {
	for _, d := range criteriChromium {
		f := filepath.Join(d, nomeCriteri)
		if !attive {
			_ = os.Remove(f)
			continue
		}
		if fileEsiste(filepath.Dir(filepath.Dir(d))) || strings.Contains(d, "chrome") || strings.Contains(d, "chromium") {
			if os.MkdirAll(d, 0o755) == nil {
				_ = os.WriteFile(f, []byte(`{"DnsOverHttpsMode": "off"}`+"\n"), 0o644)
			}
		}
	}
	b, err := os.ReadFile(criteriFirefox)
	nostro := err == nil && strings.Contains(string(b), segnoCriteriNostri)
	switch {
	case attive && err != nil && os.IsNotExist(err):
		if os.MkdirAll(filepath.Dir(criteriFirefox), 0o755) == nil {
			_ = os.WriteFile(criteriFirefox, []byte(`{"policies": {"DNSOverHTTPS": {"Enabled": false, "Locked": true}}, "comment": "`+segnoCriteriNostri+`"}`+"\n"), 0o644)
		}
	case !attive && nostro:
		_ = os.Remove(criteriFirefox)
	}
}
