//go:build !windows

package main

import "log"

func main() { log.Fatal("questo programma funziona solo su Windows") }
