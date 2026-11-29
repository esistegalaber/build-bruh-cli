// Command bruh is the Build Bruh command-line client.
package main

import (
	"os"

	"github.com/esistegalaber/build-bro-cli/internal/cli"
)

func main() {
	if err := cli.NewRootCommand().Execute(); err != nil {
		os.Exit(1)
	}
}
