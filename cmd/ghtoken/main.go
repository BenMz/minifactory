package main

import (
	"fmt"
	"os"

	"minifactory/internal/ghapp"
)

func main() {
	tok, err := ghapp.Token(os.Getenv("FACTORY_APP_ID"), os.Getenv("FACTORY_INSTALLATION_ID"), os.Getenv("FACTORY_APP_KEY"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Print(tok)
}
