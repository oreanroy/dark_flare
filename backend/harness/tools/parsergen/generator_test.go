package parsergen

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"testing"
)

const combinedEBNF = `
line = ip, " ", ident, " ", user, " [", timestamp, "] ", request, " ", status, " ", bytes, " ", referer, " ", user_agent ;

ip = (digit | "."), { digit | "." } ;
ident = token ;
user = token ;
token = (char - " "), { char - " " } ;
timestamp = { char - "]" } ;
request = '"', { char - '"' }, '"' ;
status = digit, digit, digit ;
bytes = "-" | (digit, { digit }) ;
referer = '"', { char - '"' }, '"' ;
user_agent = '"', { char - '"' }, '"' ;
digit = "0"..."9" ;
char = ? . ? ;
`

const sampleLine = `83.149.9.216 - - [17/May/2015:10:05:03 +0000] "GET /presentations/logstash-monitorama-2013/images/kibana-search.png HTTP/1.1" 200 203023 "http://semicomplete.com/presentations/logstash-monitorama-2013/" "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_9_1) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/32.0.1700.77 Safari/537.36"`

func TestMatchCombinedLog(t *testing.T) {
	g, err := ParseEBNF(combinedEBNF)
	if err != nil {
		t.Fatal(err)
	}
	caps, err := Match(g, sampleLine)
	if err != nil {
		t.Fatal(err)
	}
	if caps["ip"] != "83.149.9.216" {
		t.Fatalf("ip=%q", caps["ip"])
	}
	if caps["status"] != "200" {
		t.Fatalf("status=%q", caps["status"])
	}
	if caps["bytes"] != "203023" {
		t.Fatalf("bytes=%q", caps["bytes"])
	}
	if got := caps["request"]; got != `"GET /presentations/logstash-monitorama-2013/images/kibana-search.png HTTP/1.1"` {
		t.Fatalf("request=%q", got)
	}
}

func TestGenerateWritesParserBesideGrammar(t *testing.T) {
	dir := t.TempDir()
	grammarPath := filepath.Join(dir, "combined.ebnf")
	if err := os.WriteFile(grammarPath, []byte(combinedEBNF), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := NewParserGenerator().Generate(combinedEBNF, grammarPath)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(out) != dir {
		t.Fatalf("parser written to %s, want same folder as %s", out, dir)
	}
	if filepath.Base(out) != "combined_parser.go" {
		t.Fatalf("got %s", filepath.Base(out))
	}

	src, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	if _, err := parser.ParseFile(fset, out, src, 0); err != nil {
		t.Fatalf("generated Go is invalid: %v\n%s", err, src)
	}
}

func TestW3CEBNF(t *testing.T) {
	ebnf := `
LogLine ::= RemoteHost ' ' Ident ' ' '"' Method ' ' Path ('?' Query)? '"'
RemoteHost ::= Digit+
Ident ::= '-'
Method ::= 'GET' | 'POST'
Path ::= '/' PathChar*
Query ::= QueryChar*
Digit ::= [0-9]
Letter ::= [a-zA-Z]
Mark ::= [\-_.~:/#\[\]@!$&'()*+,;=%]
PathChar ::= Letter | Digit | Mark
QueryChar ::= PathChar | '?'
`
	g, err := ParseEBNF(ebnf)
	if err != nil {
		t.Fatal(err)
	}
	caps, err := Match(g, `10005 - "GET /a/b?x=1"`)
	if err != nil {
		t.Fatal(err)
	}
	if caps["Method"] != "GET" || caps["Query"] != "x=1" || caps["RemoteHost"] != "10005" {
		t.Fatalf("%v", caps)
	}
}

func TestCharClassAndOptional(t *testing.T) {
	ebnf := `
line = word, ["!"] ;
word = [0-9]+ ;
`
	g, err := ParseEBNF(ebnf)
	if err != nil {
		t.Fatal(err)
	}
	caps, err := Match(g, "42")
	if err != nil {
		t.Fatal(err)
	}
	if caps["word"] != "42" {
		t.Fatalf("%v", caps)
	}
	if _, err := Match(g, "42!"); err != nil {
		t.Fatal(err)
	}
}
