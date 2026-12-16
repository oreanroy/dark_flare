package parserun

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRunCountsSuccessAndFailure(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "app.log")
	body := "ok one\n\nbad\nok two\n"
	if err := os.WriteFile(logPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	parse := func(line string) (map[string]string, error) {
		if line == "bad" {
			return nil, errParse
		}
		return map[string]string{"line": line}, nil
	}
	report, err := Run(parse, logPath, Options{MaxFailures: 5})
	if err != nil {
		t.Fatal(err)
	}
	if report.Total != 3 || report.Parsed != 2 || report.Failed != 1 {
		t.Fatalf("%+v", report)
	}
	if report.Failures[0].Line != 3 || report.Failures[0].Text != "bad" {
		t.Fatalf("%+v", report.Failures)
	}
	if report.SuccessPercent < 66 || report.SuccessPercent > 67 {
		t.Fatalf("percent %v", report.SuccessPercent)
	}
}

var errParse = parseError("rejected")

type parseError string

func (e parseError) Error() string { return string(e) }
