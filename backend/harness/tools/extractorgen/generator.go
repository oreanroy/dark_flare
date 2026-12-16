package extractorgen

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/darkflare/harness/tools/parsergen"
)

// Extractor maps parser capture names onto metadata schema fields.
type Extractor struct {
	Mapping map[string]string `json:"mapping"`
}

// Generate builds a deterministic extractor from parser capture names and metadata fields.
func Generate(captures, metadata []string) Extractor {
	ext := Extractor{Mapping: map[string]string{}}
	usable := usableCaptures(captures)
	if len(usable) == 0 || len(metadata) == 0 {
		return ext
	}

	type cand struct {
		field, capture string
		score, weight  int
	}
	var cands []cand
	usedField := map[string]bool{}
	for _, field := range metadata {
		field = strings.TrimSpace(field)
		if field == "" {
			continue
		}
		for _, capName := range usable {
			score := matchScore(field, capName)
			if score < minMatchScore {
				continue
			}
			cands = append(cands, cand{field: field, capture: capName, score: score, weight: captureWeight(capName)})
		}
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].score != cands[j].score {
			return cands[i].score > cands[j].score
		}
		if cands[i].weight != cands[j].weight {
			return cands[i].weight > cands[j].weight
		}
		return cands[i].field < cands[j].field
	})
	usedCap := map[string]bool{}
	for _, c := range cands {
		if usedField[c.field] || usedCap[c.capture] {
			continue
		}
		ext.Mapping[c.field] = c.capture
		usedField[c.field] = true
		usedCap[c.capture] = true
	}
	return ext
}

func (e Extractor) Apply(parsed map[string]string) map[string]string {
	out := make(map[string]string, len(e.Mapping))
	for field, capName := range e.Mapping {
		if capName == "" {
			continue
		}
		out[field] = parsed[capName]
	}
	return out
}

func (e Extractor) Complete(fields []string) bool {
	if len(fields) == 0 {
		return false
	}
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		if strings.TrimSpace(e.Mapping[f]) == "" {
			return false
		}
	}
	return true
}

func (e Extractor) Unmapped(fields []string) []string {
	var out []string
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		if strings.TrimSpace(e.Mapping[f]) == "" {
			out = append(out, f)
		}
	}
	return out
}

func (e Extractor) Filled(parsed map[string]string, fields []string) bool {
	if len(e.Mapping) == 0 {
		return false
	}
	check := fields
	if len(check) == 0 {
		for f := range e.Mapping {
			check = append(check, f)
		}
	}
	meta := e.Apply(parsed)
	for _, f := range check {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		if strings.TrimSpace(meta[f]) == "" {
			return false
		}
	}
	return true
}

// CapturesFromGrammar returns EBNF rule names, which the parser stores as captures.
func CapturesFromGrammar(ebnf string) []string {
	g, err := parsergen.ParseEBNF(ebnf)
	if err != nil || g == nil {
		return nil
	}
	out := make([]string, 0, len(g.Rules))
	seen := map[string]bool{}
	for _, r := range g.Rules {
		if r.Name == "" || seen[r.Name] {
			continue
		}
		seen[r.Name] = true
		out = append(out, r.Name)
	}
	return out
}

var parserCapture = regexp.MustCompile(`c\["([^"]+)"\]`)

// CapturesFromParser reads named captures from generated parser Go source.
func CapturesFromParser(src string) []string {
	matches := parserCapture.FindAllStringSubmatch(src, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, m := range matches {
		name := m[1]
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

// Captures prefers parser source, then EBNF.
func Captures(parserSrc, ebnf string) []string {
	if names := CapturesFromParser(parserSrc); len(names) > 0 {
		return names
	}
	return CapturesFromGrammar(ebnf)
}

func usableCaptures(captures []string) []string {
	var out []string
	for _, name := range captures {
		if skipCapture(name) {
			continue
		}
		out = append(out, name)
	}
	return out
}

func skipCapture(name string) bool {
	n := normalize(name)
	switch n {
	case "sp", "digit", "char", "octet", "token", "ident", "letter", "hex",
		"any", "nl", "cr", "lf", "ws", "space", "logline", "line":
		return true
	}
	if strings.HasSuffix(n, "char") || strings.HasSuffix(n, "digit") {
		return true
	}
	return n == ""
}

const minMatchScore = 50

func matchScore(field, capture string) int {
	a, b := normalize(field), normalize(capture)
	if a == "" || b == "" {
		return 0
	}
	if a == b {
		return 100
	}
	if sameSynonym(a, b) {
		return 80
	}
	return 0
}

func captureWeight(name string) int {
	return len(normalize(name))
}

func normalize(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

var synonymSets = [][]string{
	{"ip", "clientip", "srcip", "sourceip", "remoteaddr", "remoteip", "hostip", "address"},
	{"timestamp", "datetime", "time", "date", "ts", "eventtime"},
	{"method", "httpmethod", "verb"},
	{"endpoint", "path", "uri", "url", "requestpath"},
	{"request", "httprequest"},
	{"statuscode", "status", "httpstatus"},
	{"useragent", "ua"},
	{"respsize", "responsesize", "size", "bytes", "bytessent", "bodybytes", "requestsize", "reqsize", "responsesizebytes"},
	{"referer", "referrer"},
	{"user", "username", "ident", "remoteuser"},
	{"host", "hostname", "servername"},
	{"protocol", "httpversion", "version"},
}

func sameSynonym(a, b string) bool {
	for _, set := range synonymSets {
		inA, inB := false, false
		for _, item := range set {
			if item == a {
				inA = true
			}
			if item == b {
				inB = true
			}
		}
		if inA && inB {
			return true
		}
	}
	return false
}

// ParseMapping reads an LLM JSON object of metadata_field -> capture_name.
func ParseMapping(reply string, captures, fields []string) (Extractor, error) {
	s := strings.TrimSpace(reply)
	if i := strings.Index(s, "```"); i >= 0 {
		rest := s[i+3:]
		if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
			head := strings.TrimSpace(rest[:nl])
			if head == "" || !strings.ContainsAny(head, "{[") {
				rest = rest[nl+1:]
			}
		}
		if end := strings.Index(rest, "```"); end >= 0 {
			rest = rest[:end]
		}
		s = strings.TrimSpace(rest)
	}
	if i := strings.Index(s, "{"); i >= 0 {
		if j := strings.LastIndex(s, "}"); j > i {
			s = s[i : j+1]
		}
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(s), &raw); err != nil {
		return Extractor{}, fmt.Errorf("extractor JSON: %w", err)
	}
	canon := map[string]string{}
	for _, c := range captures {
		canon[strings.ToLower(c)] = c
		canon[normalize(c)] = c
	}
	want := map[string]bool{}
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f != "" {
			want[f] = true
		}
	}
	ext := Extractor{Mapping: map[string]string{}}
	for k, v := range raw {
		field := strings.TrimSpace(k)
		if field == "" {
			continue
		}
		if len(want) > 0 && !want[field] {
			continue
		}
		capName := fmt.Sprint(v)
		capName = strings.TrimSpace(capName)
		if capName == "" || capName == "<nil>" {
			continue
		}
		if resolved, ok := canon[capName]; ok {
			ext.Mapping[field] = resolved
			continue
		}
		if resolved, ok := canon[strings.ToLower(capName)]; ok {
			ext.Mapping[field] = resolved
			continue
		}
		if resolved, ok := canon[normalize(capName)]; ok {
			ext.Mapping[field] = resolved
			continue
		}
	}
	if len(ext.Mapping) == 0 {
		return Extractor{}, fmt.Errorf("extractor JSON had no usable capture mappings")
	}
	return ext, nil
}
