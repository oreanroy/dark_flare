package file

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/darkflare/backend/connectors"
)

func init() {
	connectors.Register("file", Open)
	connectors.Register("logfile", Open)
}

type Config struct {
	Path  string `json:"path"`
	Glob  string `json:"glob"`
	Limit int    `json:"limit"`
}

type Connector struct {
	paths []string
}

func Open(raw json.RawMessage) (connectors.Connector, error) {
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, err
	}
	var paths []string
	if cfg.Glob != "" {
		if _, err := Confine(cfg.Glob); err != nil {
			return nil, err
		}
		matches, err := filepath.Glob(cfg.Glob)
		if err != nil {
			return nil, err
		}
		for _, match := range matches {
			safe, err := Confine(match)
			if err != nil {
				return nil, err
			}
			paths = append(paths, safe)
		}
	}
	if cfg.Path != "" {
		safe, err := Confine(cfg.Path)
		if err != nil {
			return nil, err
		}
		paths = append(paths, safe)
	}
	if len(paths) == 0 {
		return nil, errNoPath
	}
	return &Connector{paths: unique(paths)}, nil
}

var errNoPath = fmt.Errorf("file connector: set path or glob")

func (c *Connector) Kind() string { return "file" }

func (c *Connector) Close() error { return nil }

func (c *Connector) Read(ctx context.Context, window connectors.Window) ([]connectors.Record, error) {
	var out []connectors.Record
	for _, path := range c.paths {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		if window.Capped(len(out)) {
			break
		}
		recs, err := readFile(path, window, window.Limit-len(out))
		if err != nil {
			return out, err
		}
		out = append(out, recs...)
	}
	return out, nil
}

func readFile(path string, window connectors.Window, remaining int) ([]connectors.Record, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var out []connectors.Record
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	var n int64
	for sc.Scan() {
		if remaining > 0 && len(out) >= remaining {
			break
		}
		line := sc.Text()
		n++
		ts, ok := parseTS(line)
		if !ok {
			continue
		}
		rec := connectors.Record{
			Timestamp: ts,
			Line:      line,
			Source:    path,
			Offset:    n,
		}
		if !window.Accept(rec) {
			continue
		}
		out = append(out, rec)
	}
	return out, sc.Err()
}

var layouts = []string{
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02 15:04:05.000000",
	"2006-01-02 15:04:05",
	"2006/01/02 15:04:05",
	"02/Jan/2006:15:04:05 -0700",
	"02/Jan/2006:15:04:05 +0000",
}

func parseTS(line string) (time.Time, bool) {
	if i := strings.IndexByte(line, '['); i >= 0 {
		if j := strings.IndexByte(line[i+1:], ']'); j >= 0 {
			inner := line[i+1 : i+1+j]
			if ts, err := time.Parse("02/Jan/2006:15:04:05 -0700", inner); err == nil {
				return ts, true
			}
		}
	}
	s := line
	if len(s) > 40 {
		s = s[:40]
	}
	for _, layout := range layouts {
		n := len(layout)
		if len(s) < 10 {
			break
		}
		chunk := strings.TrimSpace(s)
		if len(chunk) > n+8 {
			chunk = chunk[:n+8]
		}
		for i := len(chunk); i >= 10; i-- {
			if ts, err := time.Parse(layout, strings.TrimSpace(chunk[:i])); err == nil {
				return ts, true
			}
		}
	}
	return time.Time{}, false
}

// Confine returns path when it stays inside DARKFLARE_LOG_ROOT.
// When that variable is unset, the root is the process working directory.
func Confine(path string) (string, error) {
	root, err := logRoot()
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	resolved := resolveExisting(filepath.Clean(abs))
	if err := inside(root, resolved); err != nil {
		return "", err
	}
	return resolved, nil
}

func logRoot() (string, error) {
	root := os.Getenv("DARKFLARE_LOG_ROOT")
	if root == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		root = wd
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	return resolveExisting(filepath.Clean(abs)), nil
}

// resolveExisting follows symlinks through the longest path that exists.
// macOS temp dirs are reached through /var, which is a symlink to /private/var.
func resolveExisting(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return filepath.Clean(resolved)
	}
	parent := filepath.Dir(path)
	if parent == path {
		return path
	}
	return filepath.Clean(filepath.Join(resolveExisting(parent), filepath.Base(path)))
}

func inside(root, path string) error {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("file connector: %s is outside %s", path, root)
	}
	return nil
}

func unique(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range in {
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}
