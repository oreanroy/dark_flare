package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/darkflare/harness/tools/parserun"
)

func main() {
	maxFailures := flag.Int("max-failures", 20, "how many failed lines to include")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: parserun [flags] <parser.go> <logfile>\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 2 {
		flag.Usage()
		os.Exit(2)
	}

	report, err := parserun.RunFile(flag.Arg(0), flag.Arg(1), parserun.Options{MaxFailures: *maxFailures})
	if err != nil {
		fmt.Fprintf(os.Stderr, "parserun: %v\n", err)
		os.Exit(1)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(report); err != nil {
		fmt.Fprintf(os.Stderr, "parserun: %v\n", err)
		os.Exit(1)
	}
}
