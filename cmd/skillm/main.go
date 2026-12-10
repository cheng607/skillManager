// Command skillm is the core CLI. Every action lives in internal/cli, so this
// file only maps argv to the standard streams and an exit code.
package main

import (
	"os"

	"skillm/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], cli.Options{Out: os.Stdout, Err: os.Stderr}))
}
