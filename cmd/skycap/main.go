package main

import (
	"fmt"
	"os"

	"github.com/mwistrand/skycap/cmd"
	"github.com/mwistrand/skycap/internal/terminal"
)

func main() {
	if err := cmd.NewRootCmd().Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %s\n", terminal.Text(err.Error()))
		os.Exit(1)
	}
}
