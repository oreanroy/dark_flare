# Parser generator

Compiles an EBNF grammar into a recursive-descent Go parser in the same folder.

```go
gen := parsergen.NewParserGenerator()
out, err := gen.Generate(ebnf, "grammars/apache.ebnf")
// writes grammars/apache_parser.go
```

Or:

```bash
go run ./cmd/parsergen path/to/grammar.ebnf
```

The generated parser exposes `Parse(line string) (map[string]string, error)` with named captures for each EBNF rule.

## Parser runner

Runs a generated parser against every non-empty line in a log file and prints how many lines parsed.

```bash
go run ./cmd/parserun ../test_assets/grok_ebnf_apache_parser.go ../../../assets/samples/apache_logs.txt
```

From Go, pass the parser function directly:

```go
report, err := parserun.Run(apache.Parse, "app.log", parserun.Options{})
```
