package main

import (
	"encoding/json"
	"testing"
)

func parse(t *testing.T, docs ...string) []settings {
	t.Helper()
	var out []settings
	for _, d := range docs {
		var s settings
		if err := json.Unmarshal([]byte(d), &s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

func TestConfiguredWindow(t *testing.T) {
	const m = 1_000_000
	tests := []struct {
		name, model string
		size        int
		files       []string
		env         map[string]string
		want        int
	}{
		{"unset is auto", "claude-opus-5-5", m, nil, nil, 400_000},
		{"unset on 200k model", "claude-haiku-4-5", 200_000, nil, nil, 200_000},
		{"unset on opt-in 1M", "claude-opus-4-6[1m]", m, nil, nil, m},
		{"opus 4.7 is native 1M", "claude-opus-4-7", m, nil, nil, 400_000},
		{"top level", "claude-opus-5-5", m, []string{`{"autoCompactWindow":300000}`}, nil, 300_000},
		{"model beats top level", "claude-opus-5-5[1m]", m, []string{`{"autoCompactWindow":300000,"modelSettings":{"claude-opus-5-5":{"autoCompactWindow":600000}}}`}, nil, 600_000},
		{"model auto beats top level", "claude-opus-5-5", m, []string{`{"autoCompactWindow":300000,"modelSettings":{"claude-opus-5-5":{"autoCompactWindow":"auto"}}}`}, nil, 400_000},
		{"other model's entry ignored", "claude-opus-5-5", m, []string{`{"autoCompactWindow":300000,"modelSettings":{"claude-opus-5":{"autoCompactWindow":600000}}}`}, nil, 300_000},
		{"higher file wins", "claude-opus-5-5", m, []string{`{"autoCompactWindow":200000}`, `{"modelSettings":{"claude-opus-5-5":{"autoCompactWindow":600000}}}`}, nil, 200_000},
		{"capped at model", "claude-haiku-4-5", 200_000, []string{`{"autoCompactWindow":500000}`}, nil, 200_000},
		{"env wins", "claude-opus-5-5", m, []string{`{"autoCompactWindow":300000}`}, map[string]string{"CLAUDE_CODE_AUTO_COMPACT_WINDOW": "500k"}, 500_000},
		{"env minimum", "claude-opus-5-5", m, nil, map[string]string{"CLAUDE_CODE_AUTO_COMPACT_WINDOW": "200"}, 100_000},
		{"bad env ignored", "claude-opus-5-5", m, []string{`{"autoCompactWindow":300000}`}, map[string]string{"CLAUDE_CODE_AUTO_COMPACT_WINDOW": "lots"}, 300_000},
		{"disabled in settings", "claude-opus-5-5", m, []string{`{"autoCompactEnabled":false,"autoCompactWindow":300000}`}, nil, m},
		{"disabled in env", "claude-opus-5-5", m, []string{`{"autoCompactWindow":300000}`}, map[string]string{"DISABLE_AUTO_COMPACT": "1"}, m},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, k := range []string{"CLAUDE_CODE_AUTO_COMPACT_WINDOW", "DISABLE_AUTO_COMPACT", "DISABLE_COMPACT", "CLAUDE_AUTOCOMPACT_PCT_OVERRIDE"} {
				t.Setenv(k, tt.env[k])
			}
			if got := configuredWindow(tt.model, tt.size, parse(t, tt.files...)); got != tt.want {
				t.Errorf("got %d, want %d", got, tt.want)
			}
		})
	}
}

func TestCanonicalModel(t *testing.T) {
	for id, want := range map[string]string{
		"claude-opus-5-5":                            "claude-opus-5-5",
		"claude-opus-5-5[1m]":                        "claude-opus-5-5",
		"claude-haiku-4-5-20251001":                  "claude-haiku-4-5",
		"us.anthropic.claude-opus-4-7-20260101-v1:0": "claude-opus-4-7",
		"claude-sonnet-4-5@20250929":                 "claude-sonnet-4-5",
	} {
		if got := canonicalModel(id); got != want {
			t.Errorf("%s: got %s, want %s", id, got, want)
		}
	}
}

func TestContextLimit(t *testing.T) {
	pct := func(f float64) *float64 { return &f }
	tests := []struct {
		name  string
		used  int
		pct   *float64
		want  int
		exact bool
	}{
		{"no usage yet", 0, nil, 400_000, true},
		{"matches configured", 92_000, pct(23), 400_000, true},
		{"percentage of full window", 300_000, pct(30), 1_000_000, true},
		{"overridden by flag", 150_000, pct(25), 600_000, false},
		{"too small to tell", 5_000, pct(1), 400_000, true},
	}
	for _, tt := range tests {
		got, exact := contextLimit(400_000, 1_000_000, tt.used, tt.pct)
		if got != tt.want || exact != tt.exact {
			t.Errorf("%s: got %d %v, want %d %v", tt.name, got, exact, tt.want, tt.exact)
		}
	}
}
