package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type runLog struct {
	path string
	w    *os.File
}

func findHarnessDir() string {
	wd, err := os.Getwd()
	if err != nil {
		return "."
	}
	dir := wd
	for i := 0; i < 6; i++ {
		if _, err := os.Stat(filepath.Join(dir, "prompts", "initial_parser_promt.txt")); err == nil {
			return dir
		}
		for _, candidate := range []string{
			filepath.Join(dir, "harness"),
			filepath.Join(dir, "backend", "harness"),
		} {
			if _, err := os.Stat(filepath.Join(candidate, "prompts", "initial_parser_promt.txt")); err == nil {
				return candidate
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return wd
}

func openRunLog(task string) (*runLog, error) {
	dir := filepath.Join(findHarnessDir(), "logs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	name := fmt.Sprintf("%s-%s.log", task, time.Now().UTC().Format("20060102-150405.000"))
	path := filepath.Join(dir, name)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	l := &runLog{path: path, w: f}
	l.Printf("run started task=%s", task)
	return l, nil
}

func (l *runLog) Close() error {
	if l == nil || l.w == nil {
		return nil
	}
	return l.w.Close()
}

func (l *runLog) Printf(format string, args ...any) {
	if l == nil || l.w == nil {
		return
	}
	line := fmt.Sprintf(format, args...)
	fmt.Fprintf(l.w, "%s %s\n", time.Now().UTC().Format(time.RFC3339Nano), line)
}

func (l *runLog) Section(title, body string) {
	if l == nil || l.w == nil {
		return
	}
	l.Printf("--- %s ---", title)
	body = strings.TrimRight(body, "\n")
	if body != "" {
		fmt.Fprintln(l.w, body)
	}
}

type loggingChatter struct {
	inner chatter
	log   *runLog
	n     int
}

func (c *loggingChatter) Complete(ctx context.Context, prompt string) (string, error) {
	c.n++
	c.log.Printf("llm request #%d chars=%d", c.n, len(prompt))
	c.log.Section(fmt.Sprintf("prompt #%d", c.n), prompt)
	reply, err := c.inner.Complete(ctx, prompt)
	if err != nil {
		c.log.Printf("llm request #%d error: %v", c.n, err)
		return "", err
	}
	c.log.Printf("llm reply #%d chars=%d", c.n, len(reply))
	c.log.Section(fmt.Sprintf("reply #%d", c.n), reply)
	return reply, nil
}
