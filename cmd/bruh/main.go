// Command bruh is the Build Bruh command-line client.
package main

import (
	"os"

	"github.com/esistegalaber/build-bruh-cli/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
