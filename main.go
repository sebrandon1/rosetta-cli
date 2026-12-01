// Command rosetta demos the rosetta O2IMS performance translation library.
package main

import (
	"os"

	"github.com/sebrandon1/rosetta-cli/cmd"
)

var version = "dev"

func main() {
	if err := cmd.Execute(version); err != nil {
		os.Exit(1)
	}
}
