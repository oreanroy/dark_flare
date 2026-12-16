package parserun

import (
	"bufio"
	"fmt"
	"os"
)

// LineParser is the function every generated parser exposes.
type LineParser func(line string) (map[string]string, error)

// Failure is one log line the parser rejected.
type Failure struct {
	Line  int    `json:"line"`
	Text  string `json:"text"`
	Error string `json:"error"`
}

// Report is the result of trying a parser against a log file.
type Report struct {
	Total          int       `json:"total"`
	Parsed         int       `json:"parsed"`
	Failed         int       `json:"failed"`
	SuccessPercent float64   `json:"success_percent"`
	Failures       []Failure `json:"failures"`
}

// Options controls how a run is reported.
type Options struct {
	// MaxFailures caps stored failure samples. Zero means 20.
	MaxFailures int
}

// Run parses each non-empty line of logPath with parse.
func Run(parse LineParser, logPath string, opt Options) (Report, error) {
	if parse == nil {
		return Report{}, fmt.Errorf("parser is required")
	}
	f, err := os.Open(logPath)
	if err != nil {
		return Report{}, err
	}
	defer f.Close()

	limit := opt.MaxFailures
	if limit <= 0 {
		limit = 20
	}

	var report Report
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := sc.Text()
		if line == "" {
			continue
		}
		report.Total++
		if _, err := parse(line); err != nil {
			report.Failed++
			if len(report.Failures) < limit {
				text := line
				if len(text) > 500 {
					text = text[:500]
				}
				report.Failures = append(report.Failures, Failure{
					Line:  lineNo,
					Text:  text,
					Error: err.Error(),
				})
			}
			continue
		}
		report.Parsed++
	}
	if err := sc.Err(); err != nil {
		return report, err
	}
	if report.Total > 0 {
		report.SuccessPercent = float64(report.Parsed) / float64(report.Total) * 100
	}
	if report.Failures == nil {
		report.Failures = []Failure{}
	}
	return report, nil
}
