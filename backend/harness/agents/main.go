package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/darkflare/harness/tools/llm"
	"github.com/darkflare/harness/tools/parsergen"
)

const (
	acceptPercent  = 90.0
	maxIterations  = 5
	sampleCap      = 100
	maxPromptChars = 12000
)

// promptRoot overrides prompt lookup. Tests set it; the CLI leaves it empty.
var promptRoot string

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintf(os.Stderr, "usage: agents <parse|identify|metadata|extract> (--log <file> | --text <logs>) [flags]\n")
		os.Exit(2)
	}
	switch os.Args[1] {
	case "identify":
		os.Exit(runIdentifyCmd(os.Args[2:]))
	case "metadata":
		os.Exit(runMetadataCmd(os.Args[2:]))
	case "extract":
		os.Exit(runExtractCmd(os.Args[2:]))
	case "parse":
	default:
		fmt.Fprintf(os.Stderr, "usage: agents <parse|identify|metadata|extract> (--log <file> | --text <logs>) [flags]\n")
		os.Exit(2)
	}
	fs := flag.NewFlagSet("parse", flag.ExitOnError)
	logPath := fs.String("log", "", "path to the application log file")
	logText := fs.String("text", "", "log contents, one line per record")
	appType := fs.String("app", "", "application type; empty runs identify app type")
	metadata := fs.String("metadata", "ip, method, path, status, size, user_agent", "metadata fields to capture")
	outDir := fs.String("out", "", "directory for the grammar and generated parser")
	fs.Parse(os.Args[2:])
	if (*logPath == "") == (*logText == "") {
		fmt.Fprintf(os.Stderr, "parse: pass one of --log or --text\n")
		os.Exit(2)
	}

	settings, err := openLLM()
	if err != nil {
		fmt.Fprintf(os.Stderr, "parse: %v\n", err)
		os.Exit(1)
	}
	dir := *outDir
	if dir == "" && *logPath != "" {
		dir = filepath.Dir(*logPath)
	}
	if dir == "" {
		dir = "out"
	}

	run, err := openRunLog("parse")
	if err != nil {
		fmt.Fprintf(os.Stderr, "parse: log: %v\n", err)
		os.Exit(1)
	}
	defer run.Close()
	fmt.Fprintf(os.Stderr, "parse: writing %s\n", run.path)
	run.Printf("log_path=%s app=%s metadata=%s out=%s provider=%s model=%s", *logPath, *appType, *metadata, dir, settings.Name, settings.Model)
	if *logText != "" {
		run.Printf("log_text_chars=%d", len(*logText))
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	llm := chatter(&loggingChatter{
		inner: providerClient{settings: settings, http: &http.Client{Timeout: 2 * time.Minute}},
		log:   run,
	})
	in := parseInput{
		LogPath:  *logPath,
		LogText:  *logText,
		AppType:  *appType,
		Metadata: *metadata,
		OutDir:   dir,
	}
	if in.AppType == "" {
		lines, err := inputLines(in)
		if err != nil {
			run.Printf("identify failed: %v", err)
			fmt.Fprintf(os.Stderr, "parse: %v\n", err)
			os.Exit(1)
		}
		id, err := identifyAppType(ctx, llm, lines, run)
		if err != nil {
			run.Printf("identify failed: %v", err)
			fmt.Fprintf(os.Stderr, "parse: identify: %v\n", err)
			os.Exit(1)
		}
		in.AppType = id.String()
		in.Identity = id
	}
	result, err := parse(ctx, llm, in, run)
	if err != nil {
		run.Printf("parse failed: %v", err)
		fmt.Fprintf(os.Stderr, "parse: %v\n", err)
		os.Exit(1)
	}
	if result.ApplicationType == "" {
		result.ApplicationType = in.Identity.Type
		result.ApplicationSubType = in.Identity.SubType
	}
	run.Printf("accepted=%t rounds=%d parsed=%d failed=%d percent=%.4f grammar=%s parser=%s", result.Accepted, result.Rounds, result.Parsed, result.Failed, result.SuccessPercent, result.GrammarPath, result.ParserPath)
	run.Section("final grammar", result.Grammar)
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(result); err != nil {
		fmt.Fprintf(os.Stderr, "parse: %v\n", err)
		os.Exit(1)
	}
}

func runIdentifyCmd(args []string) int {
	fs := flag.NewFlagSet("identify", flag.ExitOnError)
	logPath := fs.String("log", "", "path to the application log file")
	logText := fs.String("text", "", "log contents, one line per record")
	fs.Parse(args)
	if (*logPath == "") == (*logText == "") {
		fmt.Fprintf(os.Stderr, "identify: pass one of --log or --text\n")
		return 2
	}
	settings, err := openLLM()
	if err != nil {
		fmt.Fprintf(os.Stderr, "identify: %v\n", err)
		return 1
	}
	run, err := openRunLog("identify")
	if err != nil {
		fmt.Fprintf(os.Stderr, "identify: log: %v\n", err)
		return 1
	}
	defer run.Close()
	fmt.Fprintf(os.Stderr, "identify: writing %s\n", run.path)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	llm := chatter(&loggingChatter{
		inner: providerClient{settings: settings, http: &http.Client{Timeout: 2 * time.Minute}},
		log:   run,
	})
	lines, err := inputLines(parseInput{LogPath: *logPath, LogText: *logText})
	if err != nil {
		fmt.Fprintf(os.Stderr, "identify: %v\n", err)
		return 1
	}
	id, err := identifyAppType(ctx, llm, lines, run)
	if err != nil {
		run.Printf("identify failed: %v", err)
		fmt.Fprintf(os.Stderr, "identify: %v\n", err)
		return 1
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(id); err != nil {
		fmt.Fprintf(os.Stderr, "identify: %v\n", err)
		return 1
	}
	return 0
}

func runMetadataCmd(args []string) int {
	fs := flag.NewFlagSet("metadata", flag.ExitOnError)
	logPath := fs.String("log", "", "path to the application log file")
	logText := fs.String("text", "", "log contents, one line per record")
	parsedPath := fs.String("parsed", "", "JSON array or NDJSON of already parsed records")
	grammarPath := fs.String("grammar", "", "EBNF used to parse --log/--text into records")
	appType := fs.String("app", "", "application type; empty runs identify app type")
	fs.Parse(args)
	if *parsedPath == "" && (*logPath == "") == (*logText == "") {
		fmt.Fprintf(os.Stderr, "metadata: pass --parsed, or one of --log or --text\n")
		return 2
	}
	settings, err := openLLM()
	if err != nil {
		fmt.Fprintf(os.Stderr, "metadata: %v\n", err)
		return 1
	}
	run, err := openRunLog("metadata")
	if err != nil {
		fmt.Fprintf(os.Stderr, "metadata: log: %v\n", err)
		return 1
	}
	defer run.Close()
	fmt.Fprintf(os.Stderr, "metadata: writing %s\n", run.path)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	llm := chatter(&loggingChatter{
		inner: providerClient{settings: settings, http: &http.Client{Timeout: 2 * time.Minute}},
		log:   run,
	})

	parsed, err := loadParsedRecords(*parsedPath, *logPath, *logText, *grammarPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "metadata: %v\n", err)
		return 1
	}
	app := *appType
	if app == "" {
		lines := make([]string, 0, len(parsed))
		for _, rec := range parsed {
			if line, ok := rec["line"]; ok {
				lines = append(lines, line)
			}
		}
		if *logPath != "" || *logText != "" {
			if raw, err := inputLines(parseInput{LogPath: *logPath, LogText: *logText}); err == nil {
				lines = raw
			}
		}
		if len(lines) == 0 {
			fmt.Fprintf(os.Stderr, "metadata: set --app when using --parsed without raw lines\n")
			return 2
		}
		id, err := identifyAppType(ctx, llm, lines, run)
		if err != nil {
			fmt.Fprintf(os.Stderr, "metadata: identify: %v\n", err)
			return 1
		}
		app = id.String()
	}
	fields, err := identifyMetadata(ctx, llm, app, parsed, run)
	if err != nil {
		run.Printf("metadata failed: %v", err)
		fmt.Fprintf(os.Stderr, "metadata: %v\n", err)
		return 1
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(MetadataFields{Fields: fields}); err != nil {
		fmt.Fprintf(os.Stderr, "metadata: %v\n", err)
		return 1
	}
	return 0
}

func loadParsedRecords(parsedPath, logPath, logText, grammarPath string) ([]map[string]string, error) {
	if parsedPath != "" {
		raw, err := os.ReadFile(parsedPath)
		if err != nil {
			return nil, err
		}
		return decodeParsedFile(raw)
	}
	if grammarPath == "" {
		return nil, fmt.Errorf("pass --grammar to parse logs, or --parsed for structured records")
	}
	ebnf, err := os.ReadFile(grammarPath)
	if err != nil {
		return nil, err
	}
	lines, err := inputLines(parseInput{LogPath: logPath, LogText: logText})
	if err != nil {
		return nil, err
	}
	picked, _ := sample(lines)
	recs := parsedRecords(string(ebnf), picked, 25)
	if len(recs) == 0 {
		return nil, fmt.Errorf("grammar parsed none of the sampled lines")
	}
	return recs, nil
}

func decodeParsedFile(raw []byte) ([]map[string]string, error) {
	var recs []map[string]string
	if json.Unmarshal(raw, &recs) == nil && len(recs) > 0 {
		return recs, nil
	}
	var wrapped struct {
		Records []map[string]string `json:"records"`
	}
	if json.Unmarshal(raw, &wrapped) == nil && len(wrapped.Records) > 0 {
		return wrapped.Records, nil
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var rec map[string]string
		if json.Unmarshal([]byte(line), &rec) != nil || len(rec) == 0 {
			continue
		}
		recs = append(recs, rec)
	}
	if len(recs) == 0 {
		return nil, fmt.Errorf("parsed file had no records")
	}
	return recs, nil
}

type parseInput struct {
	LogPath  string
	LogText  string
	AppType  string
	Metadata string
	OutDir   string
	Identity AppIdentity
}

type parseResult struct {
	ApplicationType    string   `json:"application_type,omitempty"`
	ApplicationSubType string   `json:"application_sub_type,omitempty"`
	Grammar            string   `json:"grammar"`
	GrammarPath        string   `json:"grammar_path"`
	ParserPath         string   `json:"parser_path"`
	Rounds             int      `json:"rounds"`
	Total              int      `json:"total"`
	Parsed             int      `json:"parsed"`
	Failed             int      `json:"failed"`
	SuccessPercent     float64  `json:"success_percent"`
	Accepted           bool     `json:"accepted"`
	MetadataFields     []string `json:"metadata_fields,omitempty"`
}

type grammarEval struct {
	Total    int
	Parsed   int
	Failed   int
	Percent  float64
	Failures []string
}

type chatter interface {
	Complete(ctx context.Context, prompt string) (string, error)
}

type providerClient struct {
	settings llm.Settings
	http     *http.Client
}

func (p providerClient) Complete(ctx context.Context, prompt string) (string, error) {
	return p.settings.Complete(ctx, p.http, prompt)
}

func openLLM() (llm.Settings, error) {
	loadDotEnv()
	settings := llm.FromEnv()
	if err := settings.MissingKey(); err != nil {
		return llm.Settings{}, err
	}
	return settings, nil
}

func groqRetryWait(body string) time.Duration {
	const prefix = "Please try again in "
	i := strings.Index(body, prefix)
	if i < 0 {
		return 5 * time.Second
	}
	rest := body[i+len(prefix):]
	end := strings.Index(rest, "s")
	if end < 0 {
		return 5 * time.Second
	}
	secs, err := strconv.ParseFloat(strings.TrimSpace(rest[:end]), 64)
	if err != nil || secs <= 0 {
		return 5 * time.Second
	}
	return time.Duration((secs+1)*1000) * time.Millisecond
}

func parse(ctx context.Context, llm chatter, in parseInput, log *runLog) (parseResult, error) {
	lines, err := inputLines(in)
	if err != nil {
		return parseResult{}, err
	}
	if len(lines) == 0 {
		return parseResult{}, fmt.Errorf("no log lines")
	}
	if err := os.MkdirAll(in.OutDir, 0o755); err != nil {
		return parseResult{}, err
	}

	picked, rest := sample(lines)
	holdout := rest
	if len(holdout) == 0 {
		holdout = picked
	}
	log.Printf("lines=%d sample=%d holdout=%d", len(lines), len(picked), len(holdout))

	grammar, err := callLLM(ctx, llm, initialPrompt(in.AppType, in.Metadata, fitPrompt(picked)))
	if err != nil {
		return parseResult{}, err
	}
	log.Printf("initial grammar chars=%d", len(grammar))

	var result parseResult
	var generated bool
	for round := 1; round <= maxIterations; round++ {
		log.Printf("round %d generate parser", round)
		parserPath, genErr := writeParser(grammar, in.OutDir)
		if genErr != nil {
			log.Printf("round %d parser generation failed: %v", round, genErr)
			if round == maxIterations {
				break
			}
			grammar, err = callLLM(ctx, llm, parserFailurePrompt(grammar, genErr))
			if err != nil {
				return result, err
			}
			continue
		}
		generated = true
		log.Printf("round %d parser=%s", round, parserPath)
		eval, err := evaluateGrammar(grammar, holdout)
		if err != nil {
			log.Printf("round %d evaluate failed: %v", round, err)
			if round == maxIterations {
				break
			}
			grammar, err = callLLM(ctx, llm, parserFailurePrompt(grammar, err))
			if err != nil {
				return result, err
			}
			continue
		}
		log.Printf("round %d parsed=%d failed=%d percent=%.4f", round, eval.Parsed, eval.Failed, eval.Percent)
		if len(eval.Failures) > 0 {
			n := len(eval.Failures)
			if n > 20 {
				n = 20
			}
			log.Section(fmt.Sprintf("round %d failed lines (first %d of %d)", round, n, len(eval.Failures)), strings.Join(eval.Failures[:n], "\n"))
		}
		result = parseResult{
			ApplicationType:    in.Identity.Type,
			ApplicationSubType: in.Identity.SubType,
			Grammar:            grammar,
			GrammarPath:        filepath.Join(in.OutDir, "generated.ebnf"),
			ParserPath:         parserPath,
			Rounds:             round,
			Total:              eval.Total,
			Parsed:             eval.Parsed,
			Failed:             eval.Failed,
			SuccessPercent:     eval.Percent,
			Accepted:           eval.Percent > acceptPercent,
		}
		if result.Accepted || round == maxIterations {
			if recs := parsedRecords(grammar, holdout, 25); len(recs) > 0 {
				fields, metaErr := identifyMetadata(ctx, llm, in.AppType, recs, log)
				if metaErr != nil {
					log.Printf("metadata identify: %v", metaErr)
				} else {
					result.MetadataFields = fields
				}
			}
			return result, nil
		}
		grammar, err = callLLM(ctx, llm, failedLinesPrompt(grammar, fitPrompt(sampleFailed(eval.Failures))))
		if err != nil {
			return result, err
		}
	}
	if !generated {
		return result, fmt.Errorf("parser generation failed after %d attempts", maxIterations)
	}
	return result, nil
}

// callLLM sends one prompt and returns the grammar extracted from the reply.
func callLLM(ctx context.Context, llm chatter, prompt string) (string, error) {
	reply, err := llm.Complete(ctx, prompt)
	if err != nil {
		return "", err
	}
	grammar := extractGrammar(reply)
	if strings.TrimSpace(grammar) == "" {
		return "", fmt.Errorf("llm returned an empty grammar")
	}
	return grammar, nil
}

// sample picks at most 100 lines for the parse prompt and returns the remainder.
func sample(lines []string) (picked, rest []string) {
	return splitSample(lines, sampleCap)
}

// sampleFailed picks at most 100 failed lines for the iterative prompt.
func sampleFailed(lines []string) []string {
	picked, _ := splitSample(lines, sampleCap)
	return picked
}

// fitPrompt keeps at most 100 lines and stops before the Groq request grows too large.
func fitPrompt(lines []string) []string {
	if len(lines) > sampleCap {
		lines, _ = splitSample(lines, sampleCap)
	}
	out := make([]string, 0, len(lines))
	n := 0
	for _, line := range lines {
		add := len(line) + 1
		if len(out) > 0 && n+add > maxPromptChars {
			break
		}
		out = append(out, line)
		n += add
	}
	return out
}

func splitSample(lines []string, n int) (picked, rest []string) {
	if n > sampleCap {
		n = sampleCap
	}
	if n >= len(lines) {
		picked = append(picked, lines...)
		return picked, nil
	}
	if n <= 0 {
		return nil, append([]string{}, lines...)
	}
	chosen := make(map[int]bool, n)
	step := float64(len(lines)) / float64(n)
	for i := 0; i < n; i++ {
		idx := int(float64(i) * step)
		chosen[idx] = true
		picked = append(picked, lines[idx])
	}
	for i, line := range lines {
		if !chosen[i] {
			rest = append(rest, line)
		}
	}
	return picked, rest
}

// evaluateGrammar parses the lines that were not in the sample and returns the match percentage.
func evaluateGrammar(ebnf string, lines []string) (grammarEval, error) {
	grammar, err := parsergen.ParseEBNF(ebnf)
	if err != nil {
		return grammarEval{}, err
	}
	eval := grammarEval{Total: len(lines)}
	if len(lines) == 0 {
		eval.Percent = 100
		return eval, nil
	}
	for _, line := range lines {
		if _, err := parsergen.Match(grammar, line); err != nil {
			eval.Failed++
			eval.Failures = append(eval.Failures, line)
			continue
		}
		eval.Parsed++
	}
	eval.Percent = float64(eval.Parsed) / float64(eval.Total) * 100
	return eval, nil
}

func writeParser(ebnf, outDir string) (string, error) {
	grammarPath := filepath.Join(outDir, "generated.ebnf")
	if err := os.WriteFile(grammarPath, []byte(strings.TrimSpace(ebnf)+"\n"), 0o644); err != nil {
		return "", err
	}
	return parsergen.NewParserGenerator().Generate(ebnf, grammarPath)
}

func inputLines(in parseInput) ([]string, error) {
	if in.LogText != "" {
		return splitLog(in.LogText), nil
	}
	return readLines(in.LogPath)
}

func splitLog(text string) []string {
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func initialPrompt(appType, metadata string, logs []string) string {
	tmpl := initialTemplate()
	body := strings.ReplaceAll(tmpl, "{{logs..}}", strings.Join(logs, "\n"))
	body = strings.ReplaceAll(body, "{{app_type}}", appType)
	body = strings.ReplaceAll(body, "{{ }}", metadata)
	return body + "\n\n" + syntaxGuide
}

func failedLinesPrompt(grammar string, logs []string) string {
	body := strings.ReplaceAll(iterativeTemplate("failed_parsing"), "{{grammar}}", grammar)
	return body + "\n\nFailed lines:\n" + strings.Join(logs, "\n") + "\n\nReturn just the grammar in W3C EBNF format.\n" + syntaxGuide
}

func parserFailurePrompt(grammar string, genErr error) string {
	body := iterativeTemplate("Failed_parser")
	body = strings.ReplaceAll(body, "{{grammar}}", grammar)
	body = strings.ReplaceAll(body, "{{error}}", genErr.Error())
	return body + "\n" + syntaxGuide
}

const syntaxGuide = `Use this W3C EBNF syntax:
- A rule is: Name ::= expression
- The first rule matches one entire log line and must not require a trailing newline.
- Separate sequence items with a space. Alternatives use | and groups use ( ).
- expr? is optional, expr* repeats zero or more, expr+ repeats one or more.
- Refer to a rule by its name. Square brackets are character classes: [0-9], [a-zA-Z], [^"].
- Terminals are quoted strings. Any character is ? . ?
- Define every name you reference.
Do not use <names>, {1,3}, 1*expr, or a bare "." .
Return only the grammar.`

func initialTemplate() string {
	raw, err := os.ReadFile(filepath.Join(findPromptDir(), "initial_parser_promt.txt"))
	if err != nil {
		return "You are an expert in linguistics. Generate a deterministic grammar for log parsing.\nHere are some sample logs \n {{logs..}} from an {{app_type}}.\nGenerate a grammar to extract this {{ }} metadata from.\nReturn the grammar in W3C EBNF format and split out just the grammar."
	}
	text := string(raw)
	if i := strings.Index(text, "\n===="); i >= 0 {
		text = text[:i]
	}
	return strings.TrimSpace(text)
}

func iterativeTemplate(which string) string {
	raw, err := os.ReadFile(filepath.Join(findPromptDir(), "iterative_parser_prompt.txt"))
	parsing := "in the grammar {{grammar}} that you generated few of the lines failed parsing. Can you regenerate the grammar."
	generation := "The grammar that you generated {{grammar}} failed parser generation with this error {{error}}. Can you fix the issue and return the new grammar. Return just the grammar in W3C EBNF format."
	if err == nil {
		text := string(raw)
		if i := strings.Index(text, "Failed_parser"); i >= 0 {
			parsing = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text[:i]), "failed_parsing"))
			parsing = strings.TrimSpace(strings.TrimPrefix(parsing, "="))
			generation = strings.TrimSpace(text[i:])
			if eq := strings.Index(generation, "="); eq >= 0 {
				generation = strings.TrimSpace(generation[eq+1:])
			}
		}
	}
	if which == "failed_parsing" {
		return parsing
	}
	return generation
}

func findPromptDir() string {
	if promptRoot != "" {
		return promptRoot
	}
	wd, err := os.Getwd()
	if err != nil {
		return "prompts"
	}
	dir := wd
	for i := 0; i < 6; i++ {
		for _, candidate := range []string{
			filepath.Join(dir, "prompts"),
			filepath.Join(dir, "harness", "prompts"),
			filepath.Join(dir, "backend", "harness", "prompts"),
		} {
			if _, err := os.Stat(filepath.Join(candidate, "initial_parser_promt.txt")); err == nil {
				return candidate
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "prompts"
}

func extractGrammar(reply string) string {
	s := strings.TrimSpace(reply)
	if i := strings.Index(s, "```"); i >= 0 {
		rest := s[i+3:]
		if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
			head := rest[:nl]
			if !strings.Contains(head, "::=") && !strings.Contains(head, "=") {
				rest = rest[nl+1:]
			}
		}
		if end := strings.Index(rest, "```"); end >= 0 {
			rest = rest[:end]
		}
		s = rest
	}
	return strings.TrimSpace(s)
}

func readLines(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var lines []string
	buf := make([]byte, 0, 64*1024)
	for {
		chunk := make([]byte, 32*1024)
		n, err := f.Read(chunk)
		buf = append(buf, chunk[:n]...)
		for {
			i := bytes.IndexByte(buf, '\n')
			if i < 0 {
				break
			}
			line := strings.TrimRight(string(buf[:i]), "\r")
			buf = buf[i+1:]
			if line != "" {
				lines = append(lines, line)
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	if tail := strings.TrimRight(string(buf), "\r"); tail != "" {
		lines = append(lines, tail)
	}
	return lines, nil
}

func pick(lines []string, n int) []string {
	if n >= len(lines) {
		out := make([]string, len(lines))
		copy(out, lines)
		return out
	}
	out := make([]string, 0, n)
	if n == 0 || len(lines) == 0 {
		return out
	}
	step := float64(len(lines)) / float64(n)
	for i := 0; i < n; i++ {
		out = append(out, lines[int(float64(i)*step)])
	}
	return out
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// loadDotEnv reads KEY=VALUE lines from a .env file, or from every file inside a
// .env directory. It always loads the repo-root .env, then walks up from the
// working directory. Existing environment variables are left unchanged.
func loadDotEnv() {
	if root := findRepoRoot(); root != "" {
		loadEnvPath(filepath.Join(root, ".env"))
	}
	wd, err := os.Getwd()
	if err != nil {
		return
	}
	dir := wd
	for i := 0; i < 8; i++ {
		loadEnvPath(filepath.Join(dir, ".env"))
		parent := filepath.Dir(dir)
		if parent == dir {
			return
		}
		dir = parent
	}
}

func findRepoRoot() string {
	if h := findHarnessDir(); h != "." && h != "" {
		backend := filepath.Dir(h)
		root := filepath.Dir(backend)
		if filepath.Base(backend) == "backend" {
			if _, err := os.Stat(filepath.Join(root, ".env")); err == nil {
				return root
			}
			if _, err := os.Stat(filepath.Join(root, "backend")); err == nil {
				return root
			}
		}
	}
	wd, err := os.Getwd()
	if err != nil {
		return ""
	}
	dir := wd
	for i := 0; i < 8; i++ {
		if _, err := os.Stat(filepath.Join(dir, "backend")); err == nil {
			if _, err := os.Stat(filepath.Join(dir, ".env")); err == nil || dirLooksLikeRepo(dir) {
				return dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

func dirLooksLikeRepo(dir string) bool {
	_, a := os.Stat(filepath.Join(dir, "assets"))
	_, b := os.Stat(filepath.Join(dir, "README.md"))
	return a == nil || b == nil
}

func loadEnvPath(path string) {
	info, err := os.Stat(path)
	if err != nil {
		return
	}
	if info.IsDir() {
		entries, err := os.ReadDir(path)
		if err != nil {
			return
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			applyEnvFile(filepath.Join(path, entry.Name()))
		}
		return
	}
	applyEnvFile(path)
}

func applyEnvFile(path string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		if len(val) >= 2 {
			if (val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'') {
				val = val[1 : len(val)-1]
			}
		}
		if key == "" || os.Getenv(key) != "" {
			continue
		}
		_ = os.Setenv(key, val)
	}
}
