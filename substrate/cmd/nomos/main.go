// Package main provides the canonical zero-alias CLI entrypoint for the Nomos Gen 4 substrate.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/mgantlett/nomos/substrate/cli"
	"github.com/mgantlett/nomos/substrate/cli/tui"
)

func main() {
	os.Exit(run(cli.Execute, os.Stderr))
}

func run(execFn func() error, stderr io.Writer) int {
	if err := execFn(); err != nil {
		var exitCoder interface{ ExitCode() int }
		if errors.As(err, &exitCoder) && exitCoder.ExitCode() != 0 {
			if msg := err.Error(); msg != "" {
				fmt.Fprintln(stderr, msg)
			}
			return exitCoder.ExitCode()
		}
		fmt.Fprint(stderr, tui.FormatCLIError(err))
		return 1
	}
	return 0
}
