package main

import (
	"os"

	"github.com/malikharman0823/veracity-maps/cli"
)

func main() {
	os.Exit(cli.Execute(os.Args[1:]))
}
