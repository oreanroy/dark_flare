package extractorgen

import (
	"strings"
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

func TestGenerateMapsMetadataOntoCaptures(t *testing.T) {
	captures := CapturesFromGrammar(combinedEBNF)
	fields := []string{"client_ip", "timestamp", "status_code", "user_agent", "resp_size"}
	ext := Generate(captures, fields)
	if !ext.Complete(fields) {
		t.Fatalf("unmapped=%v mapping=%v captures=%v", ext.Unmapped(fields), ext.Mapping, captures)
	}
	if ext.Mapping["client_ip"] != "ip" {
		t.Fatalf("client_ip=%q", ext.Mapping["client_ip"])
	}
	if ext.Mapping["timestamp"] != "timestamp" {
		t.Fatalf("timestamp=%q", ext.Mapping["timestamp"])
	}
	if ext.Mapping["status_code"] != "status" {
		t.Fatalf("status_code=%q", ext.Mapping["status_code"])
	}
	if ext.Mapping["user_agent"] != "user_agent" {
		t.Fatalf("user_agent=%q", ext.Mapping["user_agent"])
	}
	if ext.Mapping["resp_size"] != "bytes" {
		t.Fatalf("resp_size=%q", ext.Mapping["resp_size"])
	}
}

func TestEvaluateExtractorOnSampleLogs(t *testing.T) {
	fields := []string{"client_ip", "status_code", "user_agent"}
	ext := Generate(CapturesFromGrammar(combinedEBNF), fields)
	rep, err := Evaluate(combinedEBNF, ext, []string{sampleLine, sampleLine, "not a log"}, fields)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Total != 3 || rep.Parsed != 2 || rep.Extracted != 2 {
		t.Fatalf("%+v", rep)
	}
	if !rep.Accepted() {
		t.Fatalf("expected accept %+v", rep)
	}

	preview, err := Project(combinedEBNF, ext, []string{sampleLine}, fields, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Records) != 1 || preview.Records[0].Metadata["client_ip"] != "83.149.9.216" {
		t.Fatalf("%+v", preview.Records)
	}
}

func TestCapturesFromParserSource(t *testing.T) {
	src := `
func (p *Parser) parseIP(c map[string]string) bool {
	c["IP"] = p.s[start:p.i]
	c["SP"] = p.s[start:p.i]
	c["Digit"] = p.s[start:p.i]
	return true
}
`
	got := CapturesFromParser(src)
	if len(got) != 3 || got[0] != "IP" {
		t.Fatalf("%v", got)
	}
	ext := Generate(got, []string{"client_ip"})
	if ext.Mapping["client_ip"] != "IP" {
		t.Fatalf("%v", ext.Mapping)
	}
}

func TestParseMappingResolvesCaptureNames(t *testing.T) {
	ext, err := ParseMapping(`{"client_ip":"IP","method":"Method"}`, []string{"IP", "Method", "Path"}, []string{"client_ip", "method"})
	if err != nil {
		t.Fatal(err)
	}
	if ext.Mapping["client_ip"] != "IP" || ext.Mapping["method"] != "Method" {
		t.Fatalf("%v", ext.Mapping)
	}
}

func TestEmitGoContainsMapping(t *testing.T) {
	src := EmitGo(Extractor{Mapping: map[string]string{"client_ip": "IP", "method": "Method"}})
	if !strings.Contains(src, `out["client_ip"] = parsed["IP"]`) {
		t.Fatalf("%s", src)
	}
	if !strings.Contains(src, "func Extract") {
		t.Fatalf("%s", src)
	}
}
