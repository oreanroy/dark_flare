package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/darkflare/harness/tools/extractorgen"
)

func main() {
	parserPath := flag.String("parser", "", "generated parser .go")
	grammarPath := flag.String("grammar", "", "EBNF grammar")
	fields := flag.String("fields", "", "comma-separated metadata fields")
	out := flag.String("out", "", "optional path for generated Extract Go")
	flag.Parse()
	if *fields == "" || (*parserPath == "" && *grammarPath == "") {
		fmt.Fprintf(os.Stderr, "usage: extractorgen --fields client_ip,method [--parser parser.go | --grammar grammar.ebnf] [--out extractor.go]\n")
		os.Exit(2)
	}
	var parserSrc, ebnf string
	if *parserPath != "" {
		raw, err := os.ReadFile(*parserPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "extractorgen: %v\n", err)
			os.Exit(1)
		}
		parserSrc = string(raw)
	}
	if *grammarPath != "" {
		raw, err := os.ReadFile(*grammarPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "extractorgen: %v\n", err)
			os.Exit(1)
		}
		ebnf = string(raw)
	}
	captures := extractorgen.Captures(parserSrc, ebnf)
	meta := splitCSV(*fields)
	ext := extractorgen.Generate(captures, meta)
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(ext)
	if !ext.Complete(meta) {
		fmt.Fprintf(os.Stderr, "extractorgen: unmapped fields: %s\n", strings.Join(ext.Unmapped(meta), ", "))
		os.Exit(1)
	}
	if *out != "" {
		if err := os.WriteFile(*out, []byte(extractorgen.EmitGo(ext)), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "extractorgen: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(*out)
	}
}

func splitCSV(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
