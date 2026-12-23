// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

package main

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// Windows: il risolutore ascolta su 127.0.0.1 e ::1. Il servizio (SYSTEM) imposta quei due
// indirizzi come DNS di ogni scheda di rete attiva e ricorda quelli di prima, per rimetterli
// quando il filtro si spegne. Un account standard non può cambiare il DNS delle schede. Il DNS
// della rete a cui inoltrare si legge dal registro (DhcpNameServer e NameServer originali).

const ogniControlloDns = 5 * time.Minute

func indirizziFiltro() []string { return []string{"127.0.0.1:53", "[::1]:53"} }

func powershell(script string) ([]byte, error) {
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	return cmd.Output()
}

// schedaDns: DNS di una scheda prima del filtro; Statici vuoto = presi dalla rete (DHCP).
type schedaDns struct {
	Indice  int      `json:"indice"`
	Statici []string `json:"statici"`
}

func leggiOriginali() map[int]schedaDns {
	o := map[int]schedaDns{}
	var l []schedaDns
	if caricaJSON(fileDnsOriginali(), &l) == nil {
		for _, s := range l {
			o[s.Indice] = s
		}
	}
	return o
}

func applicaDnsSistema() error {
	// Schede attive con il loro DNS attuale (IPv4 e IPv6 insieme).
	out, err := powershell(`Get-NetAdapter | Where-Object Status -eq 'Up' | ForEach-Object { $i = $_.ifIndex; [pscustomobject]@{indice=$i; server=@((Get-DnsClientServerAddress -InterfaceIndex $i -ErrorAction SilentlyContinue).ServerAddresses)} } | ConvertTo-Json -Compress`)
	if err != nil {
		return errors.New("schede di rete: " + err.Error())
	}
	var schede []struct {
		Indice int      `json:"indice"`
		Server []string `json:"server"`
	}
	t := strings.TrimSpace(string(out))
	if strings.HasPrefix(t, "{") {
		t = "[" + t + "]"
	}
	if t != "" {
		if err := json.Unmarshal([]byte(t), &schede); err != nil {
			return errors.New("schede di rete: risposta non valida")
		}
	}
	originali := leggiOriginali()
	var cambia []int
	for _, s := range schede {
		if len(s.Server) == 2 && s.Server[0] == "127.0.0.1" && s.Server[1] == "::1" {
			continue // già sul filtro
		}
		if _, ok := originali[s.Indice]; !ok {
			// Statici dal registro: se vuoti, la scheda prende il DNS dalla rete.
			statici, _ := powershell(`$g=(Get-NetAdapter -InterfaceIndex ` + itoa(s.Indice) + `).InterfaceGuid; (Get-ItemProperty "HKLM:\SYSTEM\CurrentControlSet\Services\Tcpip\Parameters\Interfaces\$g" -ErrorAction SilentlyContinue).NameServer`)
			originali[s.Indice] = schedaDns{s.Indice, campiDns(string(statici))}
		}
		cambia = append(cambia, s.Indice)
	}
	if len(cambia) == 0 {
		return nil
	}
	var l []schedaDns
	for _, s := range originali {
		l = append(l, s)
	}
	if err := salvaOriginali(l); err != nil {
		return err
	}
	var script strings.Builder
	for _, i := range cambia {
		script.WriteString(`Set-DnsClientServerAddress -InterfaceIndex ` + itoa(i) + ` -ServerAddresses ('127.0.0.1','::1') -ErrorAction Stop; `)
	}
	script.WriteString(`Clear-DnsClientCache`)
	if _, err := powershell(script.String()); err != nil {
		return errors.New("DNS delle schede non impostato: " + err.Error())
	}
	return nil
}

func togliDnsSistema() {
	var script strings.Builder
	for _, s := range leggiOriginali() {
		if len(s.Statici) == 0 {
			script.WriteString(`Set-DnsClientServerAddress -InterfaceIndex ` + itoa(s.Indice) + ` -ResetServerAddresses -ErrorAction SilentlyContinue; `)
		} else {
			script.WriteString(`Set-DnsClientServerAddress -InterfaceIndex ` + itoa(s.Indice) + ` -ServerAddresses ('` + strings.Join(s.Statici, "','") + `') -ErrorAction SilentlyContinue; `)
		}
	}
	// Anche le schede impostate sul filtro ma non ricordate (file perso) tornano al DHCP.
	script.WriteString(`Get-NetAdapter | ForEach-Object { $s=(Get-DnsClientServerAddress -InterfaceIndex $_.ifIndex -AddressFamily IPv4 -ErrorAction SilentlyContinue).ServerAddresses; if ($s -contains '127.0.0.1') { Set-DnsClientServerAddress -InterfaceIndex $_.ifIndex -ResetServerAddresses } }; Clear-DnsClientCache`)
	_, _ = powershell(script.String())
	_ = os.Remove(fileDnsOriginali())
}

// dnsDellaRete: DNS dati dalla rete (DhcpNameServer) e quelli statici di prima del filtro.
func dnsDellaRete() []string {
	out, err := powershell(`Get-ChildItem 'HKLM:\SYSTEM\CurrentControlSet\Services\Tcpip\Parameters\Interfaces' | ForEach-Object { (Get-ItemProperty $_.PSPath -ErrorAction SilentlyContinue).DhcpNameServer }`)
	var s []string
	if err == nil {
		s = campiDns(string(out))
	}
	for _, o := range leggiOriginali() {
		for _, x := range o.Statici {
			if !contiene(s, x) {
				s = append(s, x)
			}
		}
	}
	return s
}

// campiDns: indirizzi IPv4 (non di loopback) separati da spazi, virgole o righe.
func campiDns(t string) []string {
	var s []string
	for _, c := range strings.FieldsFunc(t, func(r rune) bool { return r == ' ' || r == ',' || r == '\n' || r == '\r' || r == ';' }) {
		if ip := net.ParseIP(c); ip != nil && ip.To4() != nil && !ip.IsLoopback() && !contiene(s, ip.String()) {
			s = append(s, ip.String())
		}
	}
	return s
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for ; i > 0; i /= 10 {
		b = append([]byte{byte('0' + i%10)}, b...)
	}
	return string(b)
}

// Criteri dei browser: niente DNS cifrato (Chrome, Edge, Brave, Firefox). I browser mostrano
// «gestito dalla tua organizzazione»: è giusto che si veda.
var criteriBrowser = []struct{ chiave, nome, tipo, valore string }{
	{`HKLM\SOFTWARE\Policies\Google\Chrome`, "DnsOverHttpsMode", "REG_SZ", "off"},
	{`HKLM\SOFTWARE\Policies\Microsoft\Edge`, "DnsOverHttpsMode", "REG_SZ", "off"},
	{`HKLM\SOFTWARE\Policies\BraveSoftware\Brave`, "DnsOverHttpsMode", "REG_SZ", "off"},
	{`HKLM\SOFTWARE\Policies\Mozilla\Firefox\DNSOverHTTPS`, "Enabled", "REG_DWORD", "0"},
	{`HKLM\SOFTWARE\Policies\Mozilla\Firefox\DNSOverHTTPS`, "Locked", "REG_DWORD", "1"},
}

func politicheBrowser(attive bool) {
	for _, c := range criteriBrowser {
		var cmd *exec.Cmd
		if attive {
			cmd = exec.Command("reg", "add", c.chiave, "/v", c.nome, "/t", c.tipo, "/d", c.valore, "/f")
		} else {
			cmd = exec.Command("reg", "delete", c.chiave, "/v", c.nome, "/f")
		}
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
		_ = cmd.Run()
	}
}
