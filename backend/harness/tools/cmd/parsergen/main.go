package main

import (
	"fmt"
	"os"

	"github.com/darkflare/harness/tools/parsergen"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintf(os.Stderr, "usage: parsergen <grammar.ebnf>\n")
		os.Exit(2)
	}
	out, err := parsergen.NewParserGenerator().GenerateFromFile(os.Args[1])
	if err != nil {
		fmt.Fprintf(os.Stderr, "parsergen: %v\n", err)
		os.Exit(1)
	}
	fmt.Println(out)
}
