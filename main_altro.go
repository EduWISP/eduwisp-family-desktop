// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build !windows && !linux && !darwin

package main

import "fmt"

func main() { fmt.Println("EduWISP Controllo familiare: solo per Windows.") }
