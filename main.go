// Command corcelink est la ligne de commande de CorceLink : le cloud public, les VPS, les réseaux privés et le reste
// du compte, par l'API v1. Ses commandes sont générées depuis la spécification OpenAPI (go generate ./...).
package main

import (
	"os"

	"golang.org/x/term"

	"github.com/corcelink/corcelink-cli/internal/cli"
)

// version est posée à la construction (goreleaser : -ldflags "-X main.version=…").
var version = "dev"

func main() {
	os.Exit(cli.Main(os.Args[1:], cli.Options{
		Version:   version,
		Stdin:     os.Stdin,
		Stdout:    os.Stdout,
		Stderr:    os.Stderr,
		StdinTTY:  term.IsTerminal(int(os.Stdin.Fd())),
		StdoutTTY: term.IsTerminal(int(os.Stdout.Fd())),
		StderrTTY: term.IsTerminal(int(os.Stderr.Fd())),
		ReadSecret: func() (string, error) {
			b, err := term.ReadPassword(int(os.Stdin.Fd()))
			return string(b), err
		},
	}))
}
