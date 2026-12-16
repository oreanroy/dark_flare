package extractorgen

import (
	"github.com/darkflare/harness/tools/parsergen"
)

const AcceptPercent = 90.0

// Report is the result of running an extractor over sampled log lines.
type Report struct {
	Total          int      `json:"total"`
	Parsed         int      `json:"parsed"`
	Extracted      int      `json:"extracted"`
	Failed         int      `json:"failed"`
	SuccessPercent float64  `json:"success_percent"`
	Failures       []string `json:"failures,omitempty"`
}

// Record is one sampled log line after the extractor has been applied.
type Record struct {
	Line     string            `json:"line"`
	Metadata map[string]string `json:"metadata"`
}

// Preview is an evaluation plus a sample of extracted metadata records.
type Preview struct {
	Report
	Records []Record `json:"records"`
}

// Evaluate parses each line with the grammar and applies the extractor.
func Evaluate(ebnf string, ext Extractor, lines []string, fields []string) (Report, error) {
	p, err := Project(ebnf, ext, lines, fields, 0)
	return p.Report, err
}

// Project evaluates the extractor and keeps up to limit extracted records.
func Project(ebnf string, ext Extractor, lines []string, fields []string, limit int) (Preview, error) {
	out := Preview{Report: Report{Total: len(lines), Failures: []string{}}, Records: []Record{}}
	if len(lines) == 0 {
		return out, nil
	}
	g, err := parsergen.ParseEBNF(ebnf)
	if err != nil {
		return out, err
	}
	for _, line := range lines {
		if line == "" {
			out.Total--
			continue
		}
		caps, err := parsergen.Match(g, line)
		if err != nil {
			out.Failed++
			if len(out.Failures) < 20 {
				out.Failures = append(out.Failures, line)
			}
			continue
		}
		out.Parsed++
		meta := ext.Apply(caps)
		if ext.Filled(caps, fields) {
			out.Extracted++
			if limit > 0 && len(out.Records) < limit {
				out.Records = append(out.Records, Record{Line: line, Metadata: meta})
			}
		} else {
			out.Failed++
			if len(out.Failures) < 20 {
				out.Failures = append(out.Failures, line)
			}
		}
	}
	if out.Parsed > 0 {
		out.SuccessPercent = float64(out.Extracted) / float64(out.Parsed) * 100
	}
	return out, nil
}

func (r Report) Accepted() bool {
	return r.Parsed > 0 && r.SuccessPercent > AcceptPercent
}
