package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const (
	autoWindow = 400_000 // what "auto" means on native 1M models
	minWindow  = 100_000 // smallest window Claude Code accepts
)

// compactWindow is a settings value: a token count, or 0 for "auto".
type compactWindow int

func (w *compactWindow) UnmarshalJSON(b []byte) error {
	// Anything that isn't a number ("auto", or a bad value) means auto.
	var n float64
	if json.Unmarshal(b, &n) == nil {
		*w = compactWindow(n)
	}
	return nil
}

type settings struct {
	AutoCompactEnabled *bool          `json:"autoCompactEnabled"`
	AutoCompactWindow  *compactWindow `json:"autoCompactWindow"`
	ModelSettings      map[string]struct {
		AutoCompactWindow *compactWindow `json:"autoCompactWindow"`
	} `json:"modelSettings"`
}

// loadSettings reads the settings files, highest precedence first.
func loadSettings(projectDir string) []settings {
	var paths []string
	if projectDir != "" {
		paths = append(paths,
			filepath.Join(projectDir, ".claude", "settings.local.json"),
			filepath.Join(projectDir, ".claude", "settings.json"))
	}
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		paths = append(paths, filepath.Join(dir, "settings.json"))
	} else if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths, filepath.Join(home, ".claude", "settings.json"))
	}
	var files []settings
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var s settings
		if json.Unmarshal(raw, &s) == nil {
			files = append(files, s)
		}
	}
	return files
}

var (
	modelSuffix = regexp.MustCompile(`(\[1m\]|[-@]\d{8}.*|-v\d+(:\d+)?)$`)
	// Models whose 1M window is opt-in; "auto" uses all of it.
	extendedOnly = regexp.MustCompile(`^claude-(sonnet-4|opus-4-[0-6]$)`)
)

// canonicalModel reduces a model ID to the name modelSettings is keyed by,
// e.g. "us.anthropic.claude-opus-4-7-20260101-v1:0" to "claude-opus-4-7".
func canonicalModel(id string) string {
	if i := strings.Index(id, "claude-"); i > 0 {
		id = id[i:]
	}
	id = strings.TrimSuffix(id, "[1m]")
	return modelSuffix.ReplaceAllString(id, "")
}

func envOn(name string) bool {
	switch strings.ToLower(os.Getenv(name)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// envWindow parses CLAUDE_CODE_AUTO_COMPACT_WINDOW ("200000", "500k", "1M").
func envWindow() (int, bool) {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW")))
	mult := 1.0
	switch {
	case strings.HasSuffix(v, "k"):
		v, mult = v[:len(v)-1], 1e3
	case strings.HasSuffix(v, "m"):
		v, mult = v[:len(v)-1], 1e6
	}
	n, err := strconv.ParseFloat(v, 64)
	if err != nil || !(n > 0) || n*mult > 1e9 {
		return 0, false
	}
	return int(n * mult), true
}

// configuredWindow resolves the auto-compact window from the environment and
// settings, capped at the model's context window (size).
func configuredWindow(model string, size int, files []settings) int {
	if envOn("DISABLE_AUTO_COMPACT") || envOn("DISABLE_COMPACT") {
		return size
	}
	for _, s := range files {
		if s.AutoCompactEnabled != nil {
			if !*s.AutoCompactEnabled {
				return size
			}
			break
		}
	}

	model = canonicalModel(model)
	window := 0
	if n, ok := envWindow(); ok {
		window = n
	} else {
		for _, s := range files {
			w := s.ModelSettings[model].AutoCompactWindow
			if w == nil {
				w = s.AutoCompactWindow
			}
			if w != nil {
				window = int(*w)
				break
			}
		}
	}
	if window <= 0 { // auto
		if size < 1_000_000 || extendedOnly.MatchString(model) || os.Getenv("CLAUDE_AUTOCOMPACT_PCT_OVERRIDE") != "" {
			return size
		}
		window = autoWindow
	}
	return min(max(window, minWindow), size)
}

// contextLimit returns the window used_percentage is measured against, and
// whether it is exact. Claude Code doesn't report that window, so this takes
// the configured one unless the reported percentage contradicts it, as it does
// with --autocompact, or when Claude Code raises the window for a conversation.
func contextLimit(configured, size, used int, pct *float64) (limit int, exact bool) {
	if used <= 0 || pct == nil || *pct < 2 || *pct >= 100 {
		return configured, true // too little to check against
	}
	// The percentage may be rounded either way, so allow a point each side.
	lo := float64(used) * 100 / (*pct + 1)
	hi := float64(used) * 100 / (*pct - 1)
	for _, w := range []int{configured, size} {
		if f := float64(w); f >= lo && f <= hi {
			return w, true
		}
	}
	return min(int(math.Round(float64(used)*100 / *pct)), size), false
}
