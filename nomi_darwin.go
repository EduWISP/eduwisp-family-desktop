// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build darwin

package main

// Nomi leggibili dei programmi su macOS: dalle app in /Applications e /System/Applications, il
// nome mostrato in italiano (per esempio «Calcolatrice» per Calculator), letto con plutil.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

func init() { nomeDiSistema = nomeDaApp }

var (
	unaVoltaApp sync.Once
	nomiApp     map[string]string
)

func nomeDaApp(p string) string {
	unaVoltaApp.Do(func() { nomiApp = leggiApp() })
	return nomiApp[p]
}

// plist legge un file plist (anche binario) come JSON.
func plist(file string) map[string]any {
	out, err := exec.Command("/usr/bin/plutil", "-convert", "json", "-o", "-", file).Output()
	if err != nil {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(out, &m) != nil {
		return nil
	}
	return m
}

func testo(m map[string]any, chiavi ...string) string {
	for _, k := range chiavi {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// nomeItaliano: il nome dell'app in italiano, se l'app lo ha.
func nomeItaliano(app string) string {
	risorse := filepath.Join(app, "Contents", "Resources")
	// macOS 13 e successivi: tutte le lingue in un file solo.
	if m := plist(filepath.Join(risorse, "InfoPlist.loctable")); m != nil {
		if it, ok := m["it"].(map[string]any); ok {
			if n := testo(it, "CFBundleDisplayName", "CFBundleName"); n != "" {
				return n
			}
		}
	}
	if m := plist(filepath.Join(risorse, "it.lproj", "InfoPlist.strings")); m != nil {
		return testo(m, "CFBundleDisplayName", "CFBundleName")
	}
	return ""
}

func leggiApp() map[string]string {
	nomi := map[string]string{}
	var app []string
	for _, c := range []string{"/Applications", "/Applications/Utilities", "/System/Applications", "/System/Applications/Utilities"} {
		voci, _ := os.ReadDir(c)
		for _, v := range voci {
			if strings.HasSuffix(v.Name(), ".app") {
				app = append(app, filepath.Join(c, v.Name()))
			}
		}
	}
	for _, a := range app {
		info := plist(filepath.Join(a, "Contents", "Info.plist"))
		eseguibile := testo(info, "CFBundleExecutable")
		if eseguibile == "" {
			continue
		}
		p := Programma(eseguibile)
		if _, gia := nomi[p]; gia {
			continue
		}
		nome := nomeItaliano(a)
		if nome == "" {
			nome = testo(info, "CFBundleDisplayName", "CFBundleName")
		}
		if nome == "" {
			nome = strings.TrimSuffix(filepath.Base(a), ".app")
		}
		nomi[p] = nome
	}
	return nomi
}
