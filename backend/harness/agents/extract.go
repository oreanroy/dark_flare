package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/darkflare/harness/tools/extractorgen"
)

func runExtractCmd(args []string) int {
	fs := flag.NewFlagSet("extract", flag.ExitOnError)
	logPath := fs.String("log", "", "path to sampled log file")
	logText := fs.String("text", "", "log contents, one line per record")
	grammarPath := fs.String("grammar", "", "EBNF grammar used by the parser")
	parserPath := fs.String("parser", "", "generated parser Go source")
	fields := fs.String("fields", "", "comma-separated metadata fields")
	out := fs.String("out", "", "optional path for generated extractor Go")
	fs.Parse(args)
	if *fields == "" || *grammarPath == "" || (*logPath == "") == (*logText == "") {
		fmt.Fprintf(os.Stderr, "extract: pass --grammar, --fields, and one of --log or --text\n")
		return 2
	}

	ebnf, err := os.ReadFile(*grammarPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "extract: %v\n", err)
		return 1
	}
	var parserSrc string
	if *parserPath != "" {
		raw, err := os.ReadFile(*parserPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "extract: %v\n", err)
			return 1
		}
		parserSrc = string(raw)
	}
	lines, err := inputLines(parseInput{LogPath: *logPath, LogText: *logText})
	if err != nil {
		fmt.Fprintf(os.Stderr, "extract: %v\n", err)
		return 1
	}
	meta := splitCSV(*fields)
	captures := extractorgen.Captures(parserSrc, string(ebnf))
	ext := extractorgen.Generate(captures, meta)
	rep, err := extractorgen.Evaluate(string(ebnf), ext, lines, meta)
	if err != nil {
		fmt.Fprintf(os.Stderr, "extract: %v\n", err)
		return 1
	}

	source := "generator"
	rounds := 0
	if !ext.Complete(meta) || !rep.Accepted() {
		settings, err := openLLM()
		if err != nil {
			fmt.Fprintf(os.Stderr, "extract: generator failed and %v\n", err)
			return 1
		}
		run, err := openRunLog("extract")
		if err != nil {
			fmt.Fprintf(os.Stderr, "extract: log: %v\n", err)
			return 1
		}
		defer run.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		llm := chatter(&loggingChatter{
			inner: providerClient{settings: settings, http: &http.Client{Timeout: 2 * time.Minute}},
			log:   run,
		})
		mapped, llmRep, n, err := llmExtract(ctx, llm, captures, meta, string(ebnf), lines, ext, rep)
		if err != nil {
			fmt.Fprintf(os.Stderr, "extract: %v\n", err)
			return 1
		}
		ext, rep, source, rounds = mapped, llmRep, "llm", n
	}

	payload := map[string]any{
		"mapping":         ext.Mapping,
		"source":          source,
		"rounds":          rounds,
		"total":           rep.Total,
		"parsed":          rep.Parsed,
		"extracted":       rep.Extracted,
		"failed":          rep.Failed,
		"success_percent": rep.SuccessPercent,
		"accepted":        ext.Complete(meta) && rep.Accepted(),
		"unmapped":        ext.Unmapped(meta),
		"code":            extractorgen.EmitGo(ext),
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(payload); err != nil {
		fmt.Fprintf(os.Stderr, "extract: %v\n", err)
		return 1
	}
	if *out != "" {
		if err := os.WriteFile(*out, []byte(extractorgen.EmitGo(ext)), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "extract: %v\n", err)
			return 1
		}
	}
	if !ext.Complete(meta) || !rep.Accepted() {
		return 1
	}
	return 0
}

func llmExtract(ctx context.Context, llm chatter, captures, fields []string, ebnf string, lines []string, prev extractorgen.Extractor, prevRep extractorgen.Report) (extractorgen.Extractor, extractorgen.Report, int, error) {
	var last extractorgen.Extractor
	var lastRep extractorgen.Report
	for round := 1; round <= 5; round++ {
		prompt := extractPrompt(captures, fields, prev, prevRep)
		reply, err := llm.Complete(ctx, prompt)
		if err != nil {
			return last, lastRep, round, err
		}
		mapped, err := extractorgen.ParseMapping(reply, captures, fields)
		if err != nil {
			prevRep.Failures = []string{err.Error()}
			continue
		}
		rep, err := extractorgen.Evaluate(ebnf, mapped, lines, fields)
		if err != nil {
			return mapped, rep, round, err
		}
		last, lastRep = mapped, rep
		if mapped.Complete(fields) && rep.Accepted() {
			return mapped, rep, round, nil
		}
		prev, prevRep = mapped, rep
	}
	return last, lastRep, 5, nil
}

func extractPrompt(captures, fields []string, prev extractorgen.Extractor, rep extractorgen.Report) string {
	tmpl := extractorTemplate()
	body := strings.ReplaceAll(tmpl, "{{captures}}", strings.Join(captures, ", "))
	body = strings.ReplaceAll(body, "{{metadata_fields}}", strings.Join(fields, ", "))
	body = strings.ReplaceAll(body, "{{parsed_logs}}", "")
	var b strings.Builder
	b.WriteString(strings.TrimSpace(body))
	if unmapped := prev.Unmapped(fields); len(unmapped) > 0 {
		b.WriteString("\nUnmapped metadata fields: ")
		b.WriteString(strings.Join(unmapped, ", "))
	}
	if len(rep.Failures) > 0 {
		b.WriteString("\nFailed lines:\n")
		b.WriteString(strings.Join(rep.Failures, "\n"))
	}
	b.WriteString("\n\nReturn a single valid JSON object mapping every metadata field to a capture name. No prose.")
	return b.String()
}

func extractorTemplate() string {
	raw, err := os.ReadFile(joinPrompt("extractor_generator.txt"))
	if err != nil {
		return `You map parser capture names onto a metadata schema.
Parser capture names:
{{captures}}
Metadata fields:
{{metadata_fields}}
Return a single JSON object.`
	}
	tmpl := string(raw)
	if i := strings.Index(tmpl, "\n===="); i >= 0 {
		tmpl = tmpl[:i]
	}
	return tmpl
}

func joinPrompt(name string) string {
	return findPromptDir() + string(os.PathSeparator) + name
}

func splitCSV(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
