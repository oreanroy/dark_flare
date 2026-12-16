package parsergen

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// ParserGenerator compiles an EBNF grammar into a standalone Go parser.
type ParserGenerator struct {
	// Package overrides the generated package name. Empty uses the grammar filename.
	Package string
}

func NewParserGenerator() *ParserGenerator {
	return &ParserGenerator{}
}

// Generate writes a Go parser for ebnf next to filename.
// filename is the grammar path (usually *.ebnf). The parser is written to the
// same directory as <stem>_parser.go unless filename already ends in .go.
func (g *ParserGenerator) Generate(ebnf, filename string) (string, error) {
	if strings.TrimSpace(ebnf) == "" {
		return "", fmt.Errorf("empty grammar")
	}
	if filename == "" {
		return "", fmt.Errorf("filename is required")
	}

	grammar, err := ParseEBNF(ebnf)
	if err != nil {
		return "", fmt.Errorf("parse ebnf: %w", err)
	}

	pkg := g.Package
	if pkg == "" {
		pkg = packageFromFilename(filename)
	}

	src, err := emitGo(grammar, pkg, filepath.Base(filename))
	if err != nil {
		return "", err
	}

	out := outputPath(filename)
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(out, []byte(src), 0o644); err != nil {
		return "", err
	}
	return out, nil
}

// GenerateFromFile reads an EBNF file and writes the parser beside it.
func (g *ParserGenerator) GenerateFromFile(filename string) (string, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return "", err
	}
	return g.Generate(string(data), filename)
}

func outputPath(filename string) string {
	dir := filepath.Dir(filename)
	base := filepath.Base(filename)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if strings.EqualFold(ext, ".go") {
		return filename
	}
	if strings.HasSuffix(stem, "_parser") {
		return filepath.Join(dir, stem+".go")
	}
	return filepath.Join(dir, stem+"_parser.go")
}

func packageFromFilename(filename string) string {
	base := filepath.Base(filename)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	stem = strings.TrimSuffix(stem, "_parser")
	var b strings.Builder
	for _, r := range stem {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(unicode.ToLower(r))
		case r == '_' || r == '-':
			b.WriteByte('_')
		}
	}
	name := strings.Trim(b.String(), "_")
	if name == "" || unicode.IsDigit(rune(name[0])) {
		name = "parser" + name
	}
	return name
}
