package main

import (
	"os"

	"github.com/IMetZach/mochimux/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:]))
}
