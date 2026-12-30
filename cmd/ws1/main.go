package main

import (
	"github.com/ancalabrese/ws1cli/internal/cli"
	"github.com/ancalabrese/ws1cli/internal/cli/gen"
)

func main() {
	cli.Execute(gen.Operations())
}
