// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Michele Salerno e i contributori di EduWISP

//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// edge: il percorso di Microsoft Edge, presente su Windows 10 e 11.
func edge() string {
	for _, base := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LOCALAPPDATA")} {
		if base == "" {
			continue
		}
		p := filepath.Join(base, "Microsoft", "Edge", "Application", "msedge.exe")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// ApriFinestraApp apre [url] in Edge in modalità app (senza barra degli indirizzi), con un profilo
// suo in %LOCALAPPDATA%\EduWISP\[profilo]. Senza Edge apre il browser predefinito e restituisce nil.
func ApriFinestraApp(url, profilo string, larghezza, altezza int) (*exec.Cmd, error) {
	e := edge()
	if e == "" {
		return nil, exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	}
	cmd := exec.Command(e,
		"--app="+url,
		"--user-data-dir="+filepath.Join(os.Getenv("LOCALAPPDATA"), "EduWISP", profilo),
		fmt.Sprintf("--window-size=%d,%d", larghezza, altezza),
		"--no-first-run", "--no-default-browser-check", "--disable-extensions", "--disable-sync",
	)
	return cmd, cmd.Start()
}
