package parsergen

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Grammar struct {
	Rules []Rule
}

type Rule struct {
	Name string
	Expr Expr
}

type Expr interface{ expr() }

type Alt struct{ Options []Expr }
type Seq struct{ Items []Expr }
type Repeat struct{ Item Expr }   // { expr }
type Optional struct{ Item Expr } // [ expr ]
type Ident struct{ Name string }
type Terminal struct{ Value string }
type Range struct{ From, To rune }
type AnyChar struct{}
type CharClass struct {
	Negated bool
	Ranges  [][2]rune
	Chars   []rune
}
type Exception struct{ Match, Not Expr }
type Special struct{ Pattern string } // ? regex ?
type RepeatMin struct {
	Min  int
	Item Expr
}

func (Alt) expr()       {}
func (Seq) expr()       {}
func (Repeat) expr()    {}
func (Optional) expr()  {}
func (Ident) expr()     {}
func (Terminal) expr()  {}
func (Range) expr()     {}
func (AnyChar) expr()   {}
func (CharClass) expr() {}
func (Exception) expr() {}
func (Special) expr()   {}
func (RepeatMin) expr() {}

type ebnfTok struct {
	kind tokenKind
	val  string
	pos  int
}

type tokenKind int

const (
	tokEOF tokenKind = iota
	tokIdent
	tokString
	tokAssign
	tokSemi
	tokBar
	tokComma
	tokLParen
	tokRParen
	tokLBrack
	tokRBrack
	tokLBrace
	tokRBrace
	tokMinus
	tokStar
	tokPlus
	tokQuestion
	tokDotDotDot
	tokSpecial
	tokNumber
)

type lexer struct {
	src string
	i   int
}

func (l *lexer) next() (ebnfTok, error) {
	l.skipWSAndComments()
	if l.i >= len(l.src) {
		return ebnfTok{kind: tokEOF, pos: l.i}, nil
	}
	pos := l.i
	switch l.src[l.i] {
	case ';':
		l.i++
		return ebnfTok{kind: tokSemi, pos: pos}, nil
	case '|':
		l.i++
		return ebnfTok{kind: tokBar, pos: pos}, nil
	case ',':
		l.i++
		return ebnfTok{kind: tokComma, pos: pos}, nil
	case '(':
		l.i++
		return ebnfTok{kind: tokLParen, pos: pos}, nil
	case ')':
		l.i++
		return ebnfTok{kind: tokRParen, pos: pos}, nil
	case '[':
		if cls, ok := l.tryScanCharClass(); ok {
			return ebnfTok{kind: tokSpecial, val: cls, pos: pos}, nil
		}
		l.i++
		return ebnfTok{kind: tokLBrack, pos: pos}, nil
	case ']':
		l.i++
		return ebnfTok{kind: tokRBrack, pos: pos}, nil
	case '{':
		l.i++
		return ebnfTok{kind: tokLBrace, pos: pos}, nil
	case '}':
		l.i++
		return ebnfTok{kind: tokRBrace, pos: pos}, nil
	case '-':
		l.i++
		return ebnfTok{kind: tokMinus, pos: pos}, nil
	case '*':
		l.i++
		return ebnfTok{kind: tokStar, pos: pos}, nil
	case '+':
		l.i++
		return ebnfTok{kind: tokPlus, pos: pos}, nil
	case '=':
		l.i++
		return ebnfTok{kind: tokAssign, pos: pos}, nil
	case ':':
		if strings.HasPrefix(l.src[l.i:], "::=") {
			l.i += 3
			return ebnfTok{kind: tokAssign, pos: pos}, nil
		}
		return ebnfTok{}, fmt.Errorf("unexpected ':' at byte %d", pos)
	case '.':
		if strings.HasPrefix(l.src[l.i:], "...") {
			l.i += 3
			return ebnfTok{kind: tokDotDotDot, pos: pos}, nil
		}
		return ebnfTok{}, fmt.Errorf("unexpected '.' at byte %d", pos)
	case '"', '\'':
		s, err := l.readString()
		if err != nil {
			return ebnfTok{}, err
		}
		return ebnfTok{kind: tokString, val: s, pos: pos}, nil
	case '?':
		if s, ok := l.trySpecial(); ok {
			return ebnfTok{kind: tokSpecial, val: s, pos: pos}, nil
		}
		l.i++
		return ebnfTok{kind: tokQuestion, pos: pos}, nil
	case '#':
		if s, ok := l.tryHexChar(); ok {
			return ebnfTok{kind: tokString, val: s, pos: pos}, nil
		}
		return ebnfTok{}, fmt.Errorf("unexpected '#' at byte %d", pos)
	}
	if l.src[l.i] >= '0' && l.src[l.i] <= '9' {
		start := l.i
		for l.i < len(l.src) && l.src[l.i] >= '0' && l.src[l.i] <= '9' {
			l.i++
		}
		return ebnfTok{kind: tokNumber, val: l.src[start:l.i], pos: pos}, nil
	}
	if isIdentStart(rune(l.src[l.i])) {
		start := l.i
		l.i++
		for l.i < len(l.src) {
			if l.src[l.i] == '-' && l.i+1 < len(l.src) {
				r, size := utf8.DecodeRuneInString(l.src[l.i+1:])
				if isIdentPart(r) {
					l.i++
					l.i += size
					continue
				}
			}
			r, size := utf8.DecodeRuneInString(l.src[l.i:])
			if !isIdentPart(r) {
				break
			}
			l.i += size
		}
		return ebnfTok{kind: tokIdent, val: l.src[start:l.i], pos: pos}, nil
	}
	return ebnfTok{}, fmt.Errorf("unexpected %q at byte %d", l.src[l.i:l.i+1], pos)
}

func (l *lexer) skipWSAndComments() {
	for l.i < len(l.src) {
		switch {
		case l.src[l.i] == ' ' || l.src[l.i] == '\t' || l.src[l.i] == '\n' || l.src[l.i] == '\r':
			l.i++
		case strings.HasPrefix(l.src[l.i:], "//"):
			l.i += 2
			for l.i < len(l.src) && l.src[l.i] != '\n' {
				l.i++
			}
		case strings.HasPrefix(l.src[l.i:], "#"):
			l.i++
			for l.i < len(l.src) && l.src[l.i] != '\n' {
				l.i++
			}
		case strings.HasPrefix(l.src[l.i:], "(*"):
			l.i += 2
			for l.i < len(l.src) && !strings.HasPrefix(l.src[l.i:], "*)") {
				l.i++
			}
			if l.i < len(l.src) {
				l.i += 2
			}
		case strings.HasPrefix(l.src[l.i:], "/*"):
			l.i += 2
			for l.i < len(l.src) && !strings.HasPrefix(l.src[l.i:], "*/") {
				l.i++
			}
			if l.i < len(l.src) {
				l.i += 2
			}
		default:
			return
		}
	}
}

func (l *lexer) readString() (string, error) {
	quote := l.src[l.i]
	l.i++
	var b strings.Builder
	for l.i < len(l.src) {
		if l.src[l.i] == quote {
			l.i++
			return b.String(), nil
		}
		if l.src[l.i] == '\\' && l.i+1 < len(l.src) {
			l.i++
			switch l.src[l.i] {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'r':
				b.WriteByte('\r')
			case '\\', '"', '\'':
				b.WriteByte(l.src[l.i])
			default:
				b.WriteByte(l.src[l.i])
			}
			l.i++
			continue
		}
		b.WriteByte(l.src[l.i])
		l.i++
	}
	return "", fmt.Errorf("unterminated string")
}

func (l *lexer) tryScanCharClass() (string, bool) {
	if l.i >= len(l.src) || l.src[l.i] != '[' {
		return "", false
	}
	j := l.i + 1
	negated := j < len(l.src) && l.src[j] == '^'
	for j < len(l.src) {
		switch l.src[j] {
		case ' ', '\t', '\n', '\r':
			if !negated {
				return "", false
			}
			j++
		case '\\':
			if j+1 >= len(l.src) {
				return "", false
			}
			j += 2
		case ']':
			body := l.src[l.i+1 : j]
			if body == "" || body[0] == '"' || body[0] == '\'' {
				return "", false
			}
			s := l.src[l.i : j+1]
			l.i = j + 1
			return s, true
		default:
			j++
		}
	}
	return "", false
}

// trySpecial reads an ISO special sequence ? ... ? when the ? is not a W3C optional marker.
// A special must begin with whitespace or '.' and its body must be prose, '.', or a class.
func (l *lexer) trySpecial() (string, bool) {
	if l.i >= len(l.src) || l.src[l.i] != '?' {
		return "", false
	}
	rest := l.src[l.i+1:]
	if rest == "" || (rest[0] != ' ' && rest[0] != '\t' && rest[0] != '.') {
		return "", false
	}
	end := strings.IndexByte(rest, '?')
	if end <= 0 {
		return "", false
	}
	content := rest[:end]
	if strings.Contains(content, "\n") {
		return "", false
	}
	trimmed := strings.TrimSpace(content)
	if trimmed != "." && !strings.Contains(trimmed, " ") && !strings.HasPrefix(trimmed, "[") {
		return "", false
	}
	l.i += end + 2
	return trimmed, true
}

func (l *lexer) tryHexChar() (string, bool) {
	if l.i+2 >= len(l.src) || l.src[l.i] != '#' || (l.src[l.i+1] != 'x' && l.src[l.i+1] != 'X') {
		return "", false
	}
	j := l.i + 2
	start := j
	for j < len(l.src) && isHex(l.src[j]) {
		j++
	}
	if j == start {
		return "", false
	}
	v, err := strconv.ParseInt(l.src[start:j], 16, 32)
	if err != nil {
		return "", false
	}
	l.i = j
	return string(rune(v)), true
}

func isIdentStart(r rune) bool {
	return r == '_' || unicode.IsLetter(r)
}

func isIdentPart(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

type ebnfParser struct {
	tokens []ebnfTok
	i      int
}

func ParseEBNF(src string) (*Grammar, error) {
	lex := &lexer{src: src}
	var tokens []ebnfTok
	for {
		t, err := lex.next()
		if err != nil {
			return nil, err
		}
		tokens = append(tokens, t)
		if t.kind == tokEOF {
			break
		}
	}
	p := &ebnfParser{tokens: tokens}
	g := &Grammar{}
	for p.peek().kind != tokEOF {
		rule, err := p.parseRule()
		if err != nil {
			return nil, err
		}
		g.Rules = append(g.Rules, rule)
	}
	if len(g.Rules) == 0 {
		return nil, fmt.Errorf("grammar has no rules")
	}
	return g, nil
}

func (p *ebnfParser) peek() ebnfTok { return p.tokens[p.i] }

func (p *ebnfParser) take() ebnfTok {
	t := p.tokens[p.i]
	if t.kind != tokEOF {
		p.i++
	}
	return t
}

func (p *ebnfParser) parseRule() (Rule, error) {
	name := p.take()
	if name.kind != tokIdent {
		return Rule{}, fmt.Errorf("expected rule name at byte %d", name.pos)
	}
	if p.take().kind != tokAssign {
		return Rule{}, fmt.Errorf("expected '=' or '::=' after %s", name.val)
	}
	expr, err := p.parseAlt()
	if err != nil {
		return Rule{}, err
	}
	if p.peek().kind == tokSemi {
		p.take()
	}
	return Rule{Name: name.val, Expr: expr}, nil
}

func (p *ebnfParser) parseAlt() (Expr, error) {
	left, err := p.parseSeq()
	if err != nil {
		return nil, err
	}
	if p.peek().kind != tokBar {
		return left, nil
	}
	opts := []Expr{left}
	for p.peek().kind == tokBar {
		p.take()
		next, err := p.parseSeq()
		if err != nil {
			return nil, err
		}
		opts = append(opts, next)
	}
	return Alt{Options: opts}, nil
}

func (p *ebnfParser) parseSeq() (Expr, error) {
	first, err := p.parseTerm()
	if err != nil {
		return nil, err
	}
	items := []Expr{first}
	for {
		k := p.peek().kind
		if k == tokBar || k == tokSemi || k == tokRParen || k == tokRBrack || k == tokRBrace || k == tokEOF || k == tokAssign {
			break
		}
		if k == tokIdent && p.i+1 < len(p.tokens) && p.tokens[p.i+1].kind == tokAssign {
			break
		}
		if k == tokComma {
			p.take()
		}
		next, err := p.parseTerm()
		if err != nil {
			return nil, err
		}
		items = append(items, next)
	}
	if len(items) == 1 {
		return items[0], nil
	}
	return Seq{Items: items}, nil
}

func (p *ebnfParser) parseTerm() (Expr, error) {
	factor, err := p.parseFactor()
	if err != nil {
		return nil, err
	}
	if p.peek().kind == tokMinus {
		p.take()
		not, err := p.parseFactor()
		if err != nil {
			return nil, err
		}
		return Exception{Match: factor, Not: not}, nil
	}
	return factor, nil
}

func (p *ebnfParser) parseFactor() (Expr, error) {
	times := 0
	if p.peek().kind == tokNumber && p.i+1 < len(p.tokens) && p.tokens[p.i+1].kind == tokStar {
		fmt.Sscanf(p.take().val, "%d", &times)
		p.take()
	}
	prim, err := p.parsePrimary()
	if err != nil {
		return nil, err
	}
	for {
		switch p.peek().kind {
		case tokStar:
			p.take()
			prim = Repeat{Item: prim}
		case tokPlus:
			p.take()
			prim = RepeatMin{Min: 1, Item: prim}
		case tokQuestion:
			p.take()
			prim = Optional{Item: prim}
		default:
			goto postfixed
		}
	}
postfixed:
	if times > 0 {
		items := make([]Expr, times)
		for i := range items {
			items[i] = prim
		}
		if times == 1 {
			return prim, nil
		}
		return Seq{Items: items}, nil
	}
	return prim, nil
}

func (p *ebnfParser) parsePrimary() (Expr, error) {
	t := p.peek()
	switch t.kind {
	case tokIdent:
		p.take()
		return Ident{Name: t.val}, nil
	case tokString:
		p.take()
		if p.peek().kind == tokDotDotDot {
			p.take()
			end := p.take()
			if end.kind != tokString {
				return nil, fmt.Errorf("expected string after '...'")
			}
			from, _ := utf8.DecodeRuneInString(t.val)
			to, _ := utf8.DecodeRuneInString(end.val)
			return Range{From: from, To: to}, nil
		}
		return Terminal{Value: t.val}, nil
	case tokSpecial:
		p.take()
		return specialExpr(t.val), nil
	case tokLParen:
		p.take()
		inner, err := p.parseAlt()
		if err != nil {
			return nil, err
		}
		if p.take().kind != tokRParen {
			return nil, fmt.Errorf("expected ')'")
		}
		return inner, nil
	case tokLBrace:
		p.take()
		inner, err := p.parseAlt()
		if err != nil {
			return nil, err
		}
		if p.take().kind != tokRBrace {
			return nil, fmt.Errorf("expected '}'")
		}
		return Repeat{Item: inner}, nil
	case tokLBrack:
		p.take()
		if cls, ok := p.tryCharClassBrackets(); ok {
			return cls, nil
		}
		inner, err := p.parseAlt()
		if err != nil {
			return nil, err
		}
		if p.take().kind != tokRBrack {
			return nil, fmt.Errorf("expected ']'")
		}
		return Optional{Item: inner}, nil
	default:
		return nil, fmt.Errorf("expected expression at byte %d", t.pos)
	}
}

func (p *ebnfParser) tryCharClassBrackets() (Expr, bool) {
	// Reconstruct remaining source-ish from tokens is hard; peek tokens for
	// the common [0-9] / [^"] / [a-zA-Z_] forms written as a single string-like span.
	// After consuming '[', if the next tokens look like class contents then ']'.
	start := p.i
	if p.peek().kind == tokIdent && p.i+1 < len(p.tokens) && p.tokens[p.i+1].kind == tokRBrack {
		// [digit] is optional ident, not a class
		return nil, false
	}
	// Character class written as [0-9]: number, minus, number
	if p.peek().kind == tokNumber && p.i+2 < len(p.tokens) &&
		p.tokens[p.i+1].kind == tokMinus && p.tokens[p.i+2].kind == tokNumber &&
		p.i+3 < len(p.tokens) && p.tokens[p.i+3].kind == tokRBrack {
		from, _ := utf8.DecodeRuneInString(p.take().val)
		p.take()
		to, _ := utf8.DecodeRuneInString(p.take().val)
		p.take()
		return CharClass{Ranges: [][2]rune{{from, to}}}, true
	}
	p.i = start
	return nil, false
}

func specialExpr(pat string) Expr {
	pat = strings.TrimSpace(pat)
	if pat == "." {
		return AnyChar{}
	}
	if strings.HasPrefix(pat, "[") && strings.HasSuffix(pat, "]") {
		if cls, err := parseCharClass(pat); err == nil {
			return cls
		}
	}
	if cls, ok := exceptOctets(pat); ok {
		return cls
	}
	return Special{Pattern: pat}
}

var hexCode = regexp.MustCompile(`0x([0-9A-Fa-f]+)`)

// exceptOctets turns prose specials such as
// "any octet except SP (0x20) and DQUOTE (0x22)" into a negated character class.
func exceptOctets(pat string) (CharClass, bool) {
	if !strings.Contains(strings.ToLower(pat), "except") {
		return CharClass{}, false
	}
	matches := hexCode.FindAllStringSubmatch(pat, -1)
	if len(matches) == 0 {
		return CharClass{}, false
	}
	cls := CharClass{Negated: true}
	for _, m := range matches {
		v, err := strconv.ParseInt(m[1], 16, 32)
		if err != nil {
			return CharClass{}, false
		}
		cls.Chars = append(cls.Chars, rune(v))
	}
	return cls, true
}

func parseCharClass(s string) (CharClass, error) {
	if len(s) < 2 || s[0] != '[' || s[len(s)-1] != ']' {
		return CharClass{}, fmt.Errorf("invalid class")
	}
	body := s[1 : len(s)-1]
	cls := CharClass{}
	if strings.HasPrefix(body, "^") {
		cls.Negated = true
		body = body[1:]
	}
	for i := 0; i < len(body); {
		r, n, ok := decodeClassRune(body, i)
		if !ok {
			return CharClass{}, fmt.Errorf("invalid class")
		}
		if r == '\\' {
			r2, n2, ok := decodeClassRune(body, i+n)
			if !ok {
				return CharClass{}, fmt.Errorf("invalid class escape")
			}
			cls.Chars = append(cls.Chars, r2)
			i += n + n2
			continue
		}
		if i+n < len(body) && body[i+n] == '-' && i+n+1 < len(body) && body[i+n+1] != ']' {
			to, n2, ok := decodeClassRune(body, i+n+1)
			if ok && to != '\\' {
				cls.Ranges = append(cls.Ranges, [2]rune{r, to})
				i += n + 1 + n2
				continue
			}
		}
		cls.Chars = append(cls.Chars, r)
		i += n
	}
	return cls, nil
}

func decodeClassRune(body string, i int) (rune, int, bool) {
	if i >= len(body) {
		return 0, 0, false
	}
	if strings.HasPrefix(body[i:], "#x") || strings.HasPrefix(body[i:], "#X") {
		j := i + 2
		start := j
		for j < len(body) && isHex(body[j]) {
			j++
		}
		if j == start {
			return 0, 0, false
		}
		v, err := strconv.ParseInt(body[start:j], 16, 32)
		if err != nil {
			return 0, 0, false
		}
		return rune(v), j - i, true
	}
	r, n := utf8.DecodeRuneInString(body[i:])
	if r == utf8.RuneError && n == 1 {
		return 0, 0, false
	}
	return r, n, true
}

func isHex(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

func (g *Grammar) Start() string {
	if len(g.Rules) == 0 {
		return ""
	}
	return g.Rules[0].Name
}

func (g *Grammar) ruleMap() map[string]Rule {
	m := make(map[string]Rule, len(g.Rules))
	for _, r := range g.Rules {
		m[r.Name] = r
	}
	return m
}
