package extractorgen

import (
	"testing"
)

const parserSrc = `
func (p *Parser) parseIP(c map[string]string) bool { c["IP"] = p.s[start:p.i]; return true }
func (p *Parser) parseMethod(c map[string]string) bool { c["Method"] = p.s[start:p.i]; return true }
func (p *Parser) parsePath(c map[string]string) bool { c["Path"] = p.s[start:p.i]; return true }
func (p *Parser) parseStatus(c map[string]string) bool { c["Status"] = p.s[start:p.i]; return true }
func (p *Parser) parseDateTime(c map[string]string) bool { c["DateTime"] = p.s[start:p.i]; return true }
func (p *Parser) parseSP(c map[string]string) bool { c["SP"] = p.s[start:p.i]; return true }
`

func TestGeneratorMapsParserAndMetadata(t *testing.T) {
	ext, err := New().Generate(parserSrc, []string{"client_ip", "method", "endpoint", "status_code", "timestamp"})
	if err != nil {
		t.Fatal(err)
	}
	if ext.Mapping["client_ip"] != "IP" || ext.Mapping["method"] != "Method" || ext.Mapping["endpoint"] != "Path" {
		t.Fatalf("%v", ext.Mapping)
	}
}

func TestGeneratorFailsWhenFieldCannotMap(t *testing.T) {
	_, err := New().Generate(parserSrc, []string{"client_ip", "request_hash"})
	if err == nil {
		t.Fatal("expected unmapped field error")
	}
}
