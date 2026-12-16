package parsergen

import (
	"fmt"
	"regexp"
	"unicode/utf8"
)

// Match interprets the grammar against input and returns named captures.
func Match(g *Grammar, input string) (map[string]string, error) {
	eng := &engine{
		g:     g,
		rules: g.ruleMap(),
		s:     input,
	}
	start, ok := eng.rules[g.Start()]
	if !ok {
		return nil, fmt.Errorf("missing start rule")
	}
	caps := map[string]string{}
	if !eng.matchRule(start, caps) {
		return nil, fmt.Errorf("parse error at byte %d", eng.i)
	}
	eng.skipTrailingNL()
	if eng.i != len(eng.s) {
		return caps, fmt.Errorf("unconsumed input at byte %d", eng.i)
	}
	return caps, nil
}

type engine struct {
	g     *Grammar
	rules map[string]Rule
	s     string
	i     int
}

func (e *engine) skipTrailingNL() {
	if e.i < len(e.s) && (e.s[e.i] == '\n' || e.s[e.i] == '\r') {
		if e.s[e.i] == '\r' && e.i+1 < len(e.s) && e.s[e.i+1] == '\n' {
			e.i += 2
			return
		}
		e.i++
	}
}

func (e *engine) matchRule(r Rule, caps map[string]string) bool {
	start := e.i
	if !e.matchExpr(r.Expr, caps) {
		return false
	}
	caps[r.Name] = e.s[start:e.i]
	return true
}

func (e *engine) matchExpr(expr Expr, caps map[string]string) bool {
	switch n := expr.(type) {
	case Alt:
		savedI := e.i
		savedC := cloneCaps(caps)
		for _, opt := range n.Options {
			e.i = savedI
			restoreCaps(caps, savedC)
			if e.matchExpr(opt, caps) {
				return true
			}
		}
		e.i = savedI
		restoreCaps(caps, savedC)
		return false
	case Seq:
		savedI := e.i
		savedC := cloneCaps(caps)
		for _, item := range n.Items {
			if !e.matchExpr(item, caps) {
				e.i = savedI
				restoreCaps(caps, savedC)
				return false
			}
		}
		return true
	case Repeat:
		for {
			savedI := e.i
			savedC := cloneCaps(caps)
			if !e.matchExpr(n.Item, caps) {
				e.i = savedI
				restoreCaps(caps, savedC)
				break
			}
			if e.i == savedI {
				break
			}
		}
		return true
	case RepeatMin:
		count := 0
		for {
			savedI := e.i
			savedC := cloneCaps(caps)
			if !e.matchExpr(n.Item, caps) {
				e.i = savedI
				restoreCaps(caps, savedC)
				break
			}
			if e.i == savedI {
				break
			}
			count++
		}
		return count >= n.Min
	case Optional:
		savedI := e.i
		savedC := cloneCaps(caps)
		if !e.matchExpr(n.Item, caps) {
			e.i = savedI
			restoreCaps(caps, savedC)
		}
		return true
	case Ident:
		r, ok := e.rules[n.Name]
		if !ok {
			return false
		}
		return e.matchRule(r, caps)
	case Terminal:
		if e.i+len(n.Value) > len(e.s) || e.s[e.i:e.i+len(n.Value)] != n.Value {
			return false
		}
		e.i += len(n.Value)
		return true
	case Range:
		r, size := utf8.DecodeRuneInString(e.s[e.i:])
		if size == 0 || r < n.From || r > n.To {
			return false
		}
		e.i += size
		return true
	case AnyChar:
		if e.i >= len(e.s) {
			return false
		}
		_, size := utf8.DecodeRuneInString(e.s[e.i:])
		e.i += size
		return true
	case CharClass:
		if e.i >= len(e.s) {
			return false
		}
		r, size := utf8.DecodeRuneInString(e.s[e.i:])
		ok := classContains(n, r)
		if n.Negated {
			ok = !ok
		}
		if !ok {
			return false
		}
		e.i += size
		return true
	case Exception:
		savedI := e.i
		savedC := cloneCaps(caps)
		if !e.matchExpr(n.Match, caps) {
			return false
		}
		matched := e.s[savedI:e.i]
		tmp := &engine{g: e.g, rules: e.rules, s: matched, i: 0}
		dummy := map[string]string{}
		if tmp.matchExpr(n.Not, dummy) && tmp.i == len(matched) {
			e.i = savedI
			restoreCaps(caps, savedC)
			return false
		}
		return true
	case Special:
		re, err := regexp.Compile("^" + n.Pattern)
		if err != nil {
			return false
		}
		loc := re.FindStringIndex(e.s[e.i:])
		if loc == nil || loc[0] != 0 {
			return false
		}
		e.i += loc[1]
		return true
	default:
		return false
	}
}

func classContains(c CharClass, r rune) bool {
	for _, ch := range c.Chars {
		if ch == r {
			return true
		}
	}
	for _, rng := range c.Ranges {
		if r >= rng[0] && r <= rng[1] {
			return true
		}
	}
	return false
}

func cloneCaps(m map[string]string) map[string]string {
	n := make(map[string]string, len(m))
	for k, v := range m {
		n[k] = v
	}
	return n
}

func restoreCaps(dst, src map[string]string) {
	for k := range dst {
		delete(dst, k)
	}
	for k, v := range src {
		dst[k] = v
	}
}
