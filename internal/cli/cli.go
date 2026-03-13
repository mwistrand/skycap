package cli

import "fmt"

// Run parses args and executes the appropriate command.
func Run(args []string) error {
	if len(args) == 0 {
		fmt.Println("skycap")
		return nil
	}

	switch args[0] {
	case "version":
		fmt.Println("skycap v0.0.1")
		return nil
	default:
		return fmt.Errorf("unknown command: %s", args[0])
	}
}
