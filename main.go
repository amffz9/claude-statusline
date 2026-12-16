// statusline: a Claude Code status line renderer.
// Reads the session JSON from stdin and prints a colored two-line status.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type Limit struct {
	UsedPercentage *float64 `json:"used_percentage"`
	ResetsAt       any      `json:"resets_at"`
}

type Input struct {
	Cwd     string `json:"cwd"`
	Version string `json:"version"`
	Model   struct {
		ID          string `json:"id"`
		DisplayName string `json:"display_name"`
	} `json:"model"`
	Workspace struct {
		CurrentDir string `json:"current_dir"`
		ProjectDir string `json:"project_dir"`
	} `json:"workspace"`
	OutputStyle struct {
		Name string `json:"name"`
	} `json:"output_style"`
	Cost struct {
		TotalCostUSD      float64 `json:"total_cost_usd"`
		TotalDurationMS   float64 `json:"total_duration_ms"`
		TotalLinesAdded   int     `json:"total_lines_added"`
		TotalLinesRemoved int     `json:"total_lines_removed"`
	} `json:"cost"`
	ContextWindow struct {
		ContextWindowSize int      `json:"context_window_size"`
		UsedPercentage    *float64 `json:"used_percentage"`
		TotalInputTokens  int      `json:"total_input_tokens"`
		TotalOutputTokens int      `json:"total_output_tokens"`
	} `json:"context_window"`
	RateLimits struct {
		FiveHour *Limit `json:"five_hour"`
		SevenDay *Limit `json:"seven_day"`
	} `json:"rate_limits"`
	Vim *struct {
		Mode string `json:"mode"`
	} `json:"vim"`
	Agent *struct {
		Name string `json:"name"`
	} `json:"agent"`
	Worktree *struct {
		Name   string `json:"name"`
		Branch string `json:"branch"`
	} `json:"worktree"`
}

const (
	reset   = "\x1b[0m"
	dim     = "\x1b[2m"
	bold    = "\x1b[1m"
	red     = "\x1b[31m"
	green   = "\x1b[32m"
	yellow  = "\x1b[33m"
	blue    = "\x1b[34m"
	magenta = "\x1b[35m"
	cyan    = "\x1b[36m"
)

var sep = dim + " │ " + reset

// Icons that need a Nerd Font or emoji support. STATUSLINE_ASCII=1 swaps
// them for plain text.
var (
	branchIcon = " "
	agentIcon  = "🤖 "
)

func init() {
	if v := os.Getenv("STATUSLINE_ASCII"); v != "" && v != "0" {
		branchIcon = "git:"
		agentIcon = "agent:"
	}
}

func c(color, s string) string { return color + s + reset }

func pctColor(p float64) string {
	switch {
	case p >= 80:
		return red
	case p >= 50:
		return yellow
	default:
		return green
	}
}

func bar(p float64, width int) string {
	if p < 0 {
		p = 0
	}
	if p > 100 {
		p = 100
	}
	filled := int(p/100*float64(width) + 0.5)
	return c(pctColor(p), strings.Repeat("█", filled)) + c(dim, strings.Repeat("░", width-filled))
}

func shortPath(p string) string {
	if p == "" {
		return ""
	}
	p = filepath.ToSlash(p)
	if home, err := os.UserHomeDir(); err == nil {
		h := filepath.ToSlash(home)
		if strings.EqualFold(p, h) {
			return "~"
		}
		if len(p) > len(h) && strings.EqualFold(p[:len(h)+1], h+"/") {
			p = "~" + p[len(h):]
		}
	}
	parts := strings.Split(p, "/")
	if len(parts) > 4 {
		p = parts[0] + "/…/" + strings.Join(parts[len(parts)-2:], "/")
	}
	return p
}

func git(dir string, args ...string) string {
	cmd := exec.Command("git", append([]string{"--no-optional-locks", "-C", dir}, args...)...)
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func gitInfo(dir string) string {
	if dir == "" {
		return ""
	}
	branch := git(dir, "branch", "--show-current")
	if branch == "" {
		branch = git(dir, "rev-parse", "--short", "HEAD")
		if branch == "" {
			return ""
		}
	}
	s := c(magenta, branchIcon+branch)
	if status := git(dir, "status", "--porcelain"); status != "" {
		n := len(strings.Split(status, "\n"))
		s += c(yellow, fmt.Sprintf(" ●%d", n))
	}
	if ab := git(dir, "rev-list", "--left-right", "--count", "@{upstream}...HEAD"); ab != "" {
		var behind, ahead int
		fmt.Sscanf(ab, "%d %d", &behind, &ahead)
		if ahead > 0 {
			s += c(green, fmt.Sprintf(" ↑%d", ahead))
		}
		if behind > 0 {
			s += c(red, fmt.Sprintf(" ↓%d", behind))
		}
	}
	return s
}

func parseReset(v any) time.Time {
	switch t := v.(type) {
	case float64:
		if t > 1e12 {
			return time.UnixMilli(int64(t))
		}
		return time.Unix(int64(t), 0)
	case string:
		if ts, err := time.Parse(time.RFC3339, t); err == nil {
			return ts
		}
	}
	return time.Time{}
}

func until(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := time.Until(t)
	if d <= 0 {
		return "now"
	}
	h := int(d.Hours())
	m := int(d.Minutes()) % 60
	if h >= 24 {
		return fmt.Sprintf("%dd%dh", h/24, h%24)
	}
	if h > 0 {
		return fmt.Sprintf("%dh%02dm", h, m)
	}
	return fmt.Sprintf("%dm", m)
}

func limit(label string, l *Limit) string {
	if l == nil || l.UsedPercentage == nil {
		return ""
	}
	p := *l.UsedPercentage
	s := c(dim, label+" ") + c(pctColor(p), fmt.Sprintf("%.0f%%", p))
	if r := until(parseReset(l.ResetsAt)); r != "" {
		s += c(dim, " ⟳ "+r)
	}
	return s
}

func tokens(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1000:
		return fmt.Sprintf("%.0fk", float64(n)/1e3)
	default:
		return fmt.Sprint(n)
	}
}

func duration(ms float64) string {
	d := time.Duration(ms) * time.Millisecond
	if d >= time.Hour {
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	}
	return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
}

func join(parts []string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, sep)
}

func main() {
	raw, _ := io.ReadAll(os.Stdin)
	var in Input
	if err := json.Unmarshal(raw, &in); err != nil {
		fmt.Println(c(red, "statusline: bad input"))
		return
	}

	dir := in.Workspace.CurrentDir
	if dir == "" {
		dir = in.Cwd
	}

	// Line 1: who/where
	model := in.Model.DisplayName
	if model == "" {
		model = in.Model.ID
	}
	line1 := []string{c(bold+cyan, "◆ "+model)}
	if p := shortPath(dir); p != "" {
		line1 = append(line1, c(blue, p))
	}
	line1 = append(line1, gitInfo(dir))
	if in.Worktree != nil && in.Worktree.Name != "" {
		line1 = append(line1, c(magenta, "⎇ "+in.Worktree.Name))
	}
	if in.Agent != nil && in.Agent.Name != "" {
		line1 = append(line1, c(cyan, agentIcon+in.Agent.Name))
	}
	if in.Vim != nil && in.Vim.Mode != "" {
		col := green
		if strings.EqualFold(in.Vim.Mode, "NORMAL") {
			col = blue
		}
		line1 = append(line1, c(bold+col, in.Vim.Mode))
	}
	if s := in.OutputStyle.Name; s != "" && !strings.EqualFold(s, "default") {
		line1 = append(line1, c(dim, "style:"+s))
	}

	// Line 2: usage
	var line2 []string
	cw := in.ContextWindow
	if cw.UsedPercentage != nil || cw.ContextWindowSize > 0 {
		p := 0.0
		if cw.UsedPercentage != nil {
			p = *cw.UsedPercentage
		}
		s := c(dim, "ctx ") + bar(p, 10) + " " + c(pctColor(p), fmt.Sprintf("%.0f%%", p))
		if cw.ContextWindowSize > 0 {
			configured := configuredWindow(in.Model.ID, cw.ContextWindowSize, loadSettings(in.Workspace.ProjectDir))
			limit, exact := contextLimit(configured, cw.ContextWindowSize, cw.TotalInputTokens, cw.UsedPercentage)
			of := " of "
			if !exact {
				of += "~"
			}
			s += c(dim, of+tokens(limit))
		}
		line2 = append(line2, s)
	}
	line2 = append(line2, limit("5h", in.RateLimits.FiveHour), limit("7d", in.RateLimits.SevenDay))
	if in.Cost.TotalCostUSD > 0 {
		line2 = append(line2, c(green, fmt.Sprintf("$%.2f", in.Cost.TotalCostUSD)))
	}
	if in.Cost.TotalDurationMS > 0 {
		line2 = append(line2, c(dim, "⏱ "+duration(in.Cost.TotalDurationMS)))
	}
	if in.Cost.TotalLinesAdded > 0 || in.Cost.TotalLinesRemoved > 0 {
		line2 = append(line2, c(green, fmt.Sprintf("+%d", in.Cost.TotalLinesAdded))+" "+c(red, fmt.Sprintf("-%d", in.Cost.TotalLinesRemoved)))
	}
	if in.Version != "" {
		line2 = append(line2, c(dim, "v"+in.Version))
	}

	fmt.Println(join(line1))
	if l := join(line2); l != "" {
		fmt.Println(l)
	}
}
