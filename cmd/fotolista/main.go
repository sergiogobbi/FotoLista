//go:build windows

package main

import (
	"fmt"
	"os"

	"fotolista/internal/winui"
)

func main() {
	if err := winui.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error iniciando FotoLista: %v\n", err)
		os.Exit(1)
	}
}
