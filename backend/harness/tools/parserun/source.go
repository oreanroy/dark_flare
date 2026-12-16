package parserun

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// RunFile compiles a generated parser .go file and runs it over logPath.
// The parser must declare Parse(line string) (map[string]string, error).
func RunFile(parserPath, logPath string, opt Options) (Report, error) {
	src, err := os.ReadFile(parserPath)
	if err != nil {
		return Report{}, err
	}
	if !strings.Contains(string(src), "func Parse(line string)") {
		return Report{}, fmt.Errorf("%s does not declare Parse(line string)", parserPath)
	}
	if _, err := os.Stat(logPath); err != nil {
		return Report{}, err
	}

	dir, err := os.MkdirTemp("", "parserun-*")
	if err != nil {
		return Report{}, err
	}
	defer os.RemoveAll(dir)

	if err := os.Mkdir(filepath.Join(dir, "gen"), 0o755); err != nil {
		return Report{}, err
	}
	if err := os.WriteFile(filepath.Join(dir, "gen", "parser.go"), src, 0o644); err != nil {
		return Report{}, err
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module parserun\n\ngo 1.22\n"), 0o644); err != nil {
		return Report{}, err
	}

	limit := opt.MaxFailures
	if limit <= 0 {
		limit = 20
	}
	mainSrc := fmt.Sprintf(driverSource, limit)
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(mainSrc), 0o644); err != nil {
		return Report{}, err
	}

	absLog, err := filepath.Abs(logPath)
	if err != nil {
		return Report{}, err
	}
	cmd := exec.Command("go", "run", ".", absLog)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return Report{}, fmt.Errorf("run parser: %s", msg)
	}
	var report Report
	if err := json.Unmarshal(out, &report); err != nil {
		return Report{}, fmt.Errorf("read parser report: %w\n%s", err, out)
	}
	return report, nil
}

const driverSource = `package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"

	gen "parserun/gen"
)

func main() {
	f, err := os.Open(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer f.Close()

	type failure struct {
		Line  int    ` + "`json:\"line\"`" + `
		Text  string ` + "`json:\"text\"`" + `
		Error string ` + "`json:\"error\"`" + `
	}
	type report struct {
		Total          int       ` + "`json:\"total\"`" + `
		Parsed         int       ` + "`json:\"parsed\"`" + `
		Failed         int       ` + "`json:\"failed\"`" + `
		SuccessPercent float64   ` + "`json:\"success_percent\"`" + `
		Failures       []failure ` + "`json:\"failures\"`" + `
	}

	var rep report
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	lineNo := 0
	limit := %d
	for sc.Scan() {
		lineNo++
		line := sc.Text()
		if line == "" {
			continue
		}
		rep.Total++
		if _, err := gen.Parse(line); err != nil {
			rep.Failed++
			if len(rep.Failures) < limit {
				text := line
				if len(text) > 500 {
					text = text[:500]
				}
				rep.Failures = append(rep.Failures, failure{Line: lineNo, Text: text, Error: err.Error()})
			}
			continue
		}
		rep.Parsed++
	}
	if err := sc.Err(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if rep.Total > 0 {
		rep.SuccessPercent = float64(rep.Parsed) / float64(rep.Total) * 100
	}
	if rep.Failures == nil {
		rep.Failures = []failure{}
	}
	if err := json.NewEncoder(os.Stdout).Encode(rep); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
`
