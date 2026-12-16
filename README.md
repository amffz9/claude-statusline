# claude-statusline

A two-line status line for [Claude Code](https://claude.com/claude-code): model,
directory, git branch/dirty/ahead-behind, worktree, agent and vim mode on the
first line; context-window bar, 5h/7d rate limits, cost, duration, lines changed
and version on the second. One static binary, no dependencies.

## Install

With Go:

```sh
go install github.com/amffz9/claude-statusline@latest
```

Without Go, download the binary for your platform from
[Releases](https://github.com/amffz9/claude-statusline/releases/latest), rename
it to `claude-statusline` (`claude-statusline.exe` on Windows), put it on your
`PATH`, and on macOS/Linux `chmod +x` it.

## Configure

In `~/.claude/settings.json`:

```json
"statusLine": {
  "type": "command",
  "command": "claude-statusline",
  "padding": 0
}
```

If the binary isn't on the `PATH` Claude Code sees, use its absolute path.

## Fonts

The branch icon needs a [Nerd Font](https://www.nerdfonts.com/). Without one, set
`STATUSLINE_ASCII=1` (for example in the `env` block of `settings.json`) to use
plain-text labels for the branch and agent.

## Context limit

`ctx 23% of 400k` is measured against your auto-compact window, not the model's
full context window. Claude Code doesn't report that window, so it is read from
`CLAUDE_CODE_AUTO_COMPACT_WINDOW` and `autoCompactWindow` in your user, project and
local settings. If the reported percentage doesn't fit (for example under
`--autocompact`), the limit is estimated from the percentage and shown with a `~`.
With auto-compact off, it is the model's window.

## Release

Push a `v*` tag; the workflow builds Linux, macOS and Windows binaries
(amd64 and arm64) and attaches them to a GitHub release.
