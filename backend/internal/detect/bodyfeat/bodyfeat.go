package bodyfeat

import (
	"encoding/json"
	"hash/fnv"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	reEmail      = regexp.MustCompile(`(?i)[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}`)
	reCard       = regexp.MustCompile(`\b(?:\d[ -]*?){13,16}\b`)
	reSSN        = regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b`)
	reJWT        = regexp.MustCompile(`eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+`)
	reJSONSecret = regexp.MustCompile(`(?i)"(password|authorization|token)"\s*:\s*"(?:\\.|[^"\\])*"`)
	reKVSecret   = regexp.MustCompile(`(?i)\b(password|authorization|token)\b\s*[:=]\s*(?:bearer\s+)?\S+`)
)

// MaxPayloadBytes is the per-side cap for a stored investigation payload.
// Shorter values are stored in full after masking.
const MaxPayloadBytes = 20 * 1024

// RequestFields and ResponseFields are extractor keys that carry raw bodies.
var (
	RequestFields  = []string{"body", "request_body", "payload", "post_data", "json_body"}
	ResponseFields = []string{"response_body", "response", "resp"}
)

// Side is one masked request or response ready to store.
type Side struct {
	Text      string
	Truncated bool
}

// Mask replaces emails, card numbers, SSNs, JWTs, and password, authorization,
// and token values. It does not truncate.
func Mask(s string) string {
	s = reEmail.ReplaceAllString(s, "[email]")
	s = reJWT.ReplaceAllString(s, "[jwt]")
	s = reSSN.ReplaceAllString(s, "[ssn]")
	s = reCard.ReplaceAllString(s, "[card]")
	s = reJSONSecret.ReplaceAllString(s, `"$1":"[redacted]"`)
	s = reKVSecret.ReplaceAllString(s, `$1=[redacted]`)
	return s
}

// Prepare masks s and truncates only when the masked text is over MaxPayloadBytes.
func Prepare(s string) Side {
	masked := Mask(s)
	if len(masked) <= MaxPayloadBytes {
		return Side{Text: masked}
	}
	return Side{Text: cutBytes(masked, MaxPayloadBytes), Truncated: true}
}

func cutBytes(s string, n int) string {
	if n >= len(s) {
		return s
	}
	if n <= 0 {
		return ""
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// FieldValue returns the first non-empty meta value for keys, case-insensitively.
func FieldValue(meta map[string]string, keys []string) string {
	if len(meta) == 0 {
		return ""
	}
	lower := make(map[string]string, len(meta))
	for k, v := range meta {
		lower[strings.ToLower(strings.TrimSpace(k))] = v
	}
	for _, k := range keys {
		if v := strings.TrimSpace(lower[strings.ToLower(k)]); v != "" {
			return v
		}
	}
	return ""
}

var sqlKW = []string{"union select", "insert into", "drop table", "or 1=1", "sleep(", "benchmark("}
var xssKW = []string{"<script", "javascript:", "onerror=", "onload="}
var sstiKW = []string{"{{", "${", "freemarker"}
var travKW = []string{"../", "..\\", "/etc/passwd"}
var jndiKW = []string{"${jndi", "ldap://"}
var ssrfKW = []string{"169.254.169.254", "metadata.google.internal", "file://", "localhost"}
var crlfKW = []string{"%0d%0a", "\r\n"}

// Indicators derives PII-safe body metadata. Never returns the raw body or PII values.
func Indicators(body string) map[string]string {
	out := map[string]string{}
	if strings.TrimSpace(body) == "" {
		return out
	}
	out["body_bytes"] = strconv.Itoa(len(body))
	out["body_entropy"] = strconv.FormatFloat(entropy(body), 'f', 2, 64)
	out["body_sql_kw"] = strconv.Itoa(countHits(body, sqlKW))
	out["body_xss_kw"] = strconv.Itoa(countHits(body, xssKW))
	out["body_ssti"] = strconv.Itoa(countHits(body, sstiKW))
	out["body_path_trav"] = strconv.Itoa(countHits(body, travKW))
	out["body_jndi"] = strconv.Itoa(countHits(body, jndiKW))
	out["body_ssrf_kw"] = strconv.Itoa(countHits(body, ssrfKW))
	out["body_crlf"] = strconv.Itoa(countHits(body, crlfKW))
	out["body_decode_layers"] = strconv.Itoa(decodeLayers(body))
	if reEmail.MatchString(body) {
		out["pii_email"] = "1"
	} else {
		out["pii_email"] = "0"
	}
	if reCard.MatchString(body) {
		out["pii_card"] = "1"
	} else {
		out["pii_card"] = "0"
	}
	if reSSN.MatchString(body) {
		out["pii_ssn"] = "1"
	} else {
		out["pii_ssn"] = "0"
	}
	if reJWT.MatchString(body) {
		out["body_jwt"] = "1"
	}
	if strings.Contains(body, "O:") || strings.Contains(body, "rO0") {
		out["body_serialized"] = "1"
	}
	schema, depth, keys := jsonShape(body)
	if schema != "" {
		out["body_schema_hash"] = schema
		out["body_json_depth"] = strconv.Itoa(depth)
		out["body_key_count"] = strconv.Itoa(keys)
	}
	magic := magicClass(body)
	out["body_magic"] = magic
	return out
}

func countHits(s string, needles []string) int {
	low := strings.ToLower(s)
	n := 0
	for _, x := range needles {
		if strings.Contains(low, strings.ToLower(x)) {
			n++
		}
	}
	return n
}

func entropy(s string) float64 {
	if s == "" {
		return 0
	}
	var freq [256]int
	for i := 0; i < len(s); i++ {
		freq[s[i]]++
	}
	n := float64(len(s))
	var h float64
	for _, c := range freq {
		if c == 0 {
			continue
		}
		p := float64(c) / n
		h -= p * math.Log2(p)
	}
	return h
}

func decodeLayers(s string) int {
	layers := 0
	cur := s
	for i := 0; i < 4; i++ {
		next, err := url.QueryUnescape(cur)
		if err != nil || next == cur {
			break
		}
		if next == cur {
			break
		}
		cur = next
		layers++
	}
	return layers
}

func jsonShape(s string) (hash string, depth, keys int) {
	trim := strings.TrimSpace(s)
	if trim == "" || (trim[0] != '{' && trim[0] != '[') {
		return "", 0, 0
	}
	var v any
	if err := json.Unmarshal([]byte(trim), &v); err != nil {
		return "", 0, 0
	}
	names, d := walkShape(v, 1)
	sort.Strings(names)
	h := fnv.New64a()
	_, _ = h.Write([]byte(strings.Join(names, "\n")))
	return strconv.FormatUint(h.Sum64(), 16), d, len(names)
}

func walkShape(v any, depth int) ([]string, int) {
	maxD := depth
	var names []string
	switch t := v.(type) {
	case map[string]any:
		for k, child := range t {
			names = append(names, k+":"+valueKind(child))
			n, d := walkShape(child, depth+1)
			names = append(names, n...)
			if d > maxD {
				maxD = d
			}
		}
	case []any:
		if len(t) > 0 {
			n, d := walkShape(t[0], depth+1)
			names = append(names, n...)
			if d > maxD {
				maxD = d
			}
		}
	}
	return names, maxD
}

func valueKind(v any) string {
	switch v.(type) {
	case string:
		return "s"
	case float64:
		return "n"
	case bool:
		return "b"
	case nil:
		return "null"
	case map[string]any:
		return "obj"
	case []any:
		return "arr"
	default:
		return "x"
	}
}

func magicClass(s string) string {
	b := []byte(s)
	if len(b) >= 4 && b[0] == 0x7f && b[1] == 'E' && b[2] == 'L' && b[3] == 'F' {
		return "elf"
	}
	if len(b) >= 2 && b[0] == 'P' && b[1] == 'K' {
		return "zip"
	}
	if len(b) >= 5 && string(b[:5]) == "%PDF-" {
		return "pdf"
	}
	if len(b) >= 3 && b[0] == 0xff && b[1] == 0xd8 && b[2] == 0xff {
		return "image"
	}
	return "unknown"
}

func LooksLikeBody(field string) bool {
	f := strings.ToLower(strings.TrimSpace(field))
	switch f {
	case "body", "request_body", "payload", "post_data", "json_body":
		return true
	default:
		return false
	}
}

func FromMetadata(meta map[string]string) map[string]string {
	var body string
	for k, v := range meta {
		if LooksLikeBody(k) && strings.TrimSpace(v) != "" {
			body = v
			break
		}
	}
	if body == "" {
		var blob strings.Builder
		for k, v := range meta {
			if k == "" {
				continue
			}
			if unicode.IsLetter(rune(k[0])) && len(v) > 80 && (strings.Contains(v, "{") || strings.Contains(v, "=")) {
				blob.WriteString(v)
			}
		}
		if blob.Len() == 0 {
			return nil
		}
		body = blob.String()
	}
	out := Indicators(body)
	out["body_magic_mismatch"] = magicMismatch(meta, out["body_magic"])
	return out
}

// StripBodyFields removes raw request-body fields so they are not stored.
func StripBodyFields(meta map[string]string) {
	for k := range meta {
		if LooksLikeBody(k) {
			delete(meta, k)
		}
	}
}

func magicMismatch(meta map[string]string, magic string) string {
	ct := strings.ToLower(strings.TrimSpace(meta["content_type"]))
	if ct == "" {
		ct = strings.ToLower(strings.TrimSpace(meta["mime"]))
	}
	if ct == "" || magic == "" || magic == "unknown" {
		return "0"
	}
	if strings.Contains(ct, magic) {
		return "0"
	}
	if magic == "image" && strings.Contains(ct, "image/") {
		return "0"
	}
	if magic == "zip" && (strings.Contains(ct, "zip") || strings.Contains(ct, "octet-stream")) {
		return "0"
	}
	if magic == "pdf" && strings.Contains(ct, "pdf") {
		return "0"
	}
	if strings.Contains(ct, "json") || strings.Contains(ct, "xml") || strings.Contains(ct, "text/") {
		if magic == "elf" || magic == "zip" || magic == "pdf" || magic == "image" {
			return "1"
		}
	}
	return "0"
}

// FieldNames lists indicator keys derived from request bodies.
func FieldNames() []string {
	return []string{
		"body_bytes", "body_entropy", "body_sql_kw", "body_xss_kw", "body_ssti",
		"body_path_trav", "body_jndi", "body_ssrf_kw", "body_crlf", "body_decode_layers",
		"pii_email", "pii_card", "pii_ssn", "body_jwt", "body_serialized",
		"body_schema_hash", "body_json_depth", "body_key_count", "body_magic", "body_magic_mismatch",
	}
}
