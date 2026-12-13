package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/skillmasterai/skillmaster-cli/internal/prompt"
	"github.com/skillmasterai/skillmaster-cli/internal/rule"
)

// hintText is the one notice ADR 0249 allows, now carrying the version's line diff (ADR 0262).
//
// **It says what changed.** A bare "update the rule" is the shape of a prompt injection: an
// instruction to overwrite a file, with no reason and no diff. The version note, the changed lines,
// and why the file matters make it the product's own instruction that a person can check first.
//
// **It names no file and no path.** Which file an agent reads is the agent's own fact: a list here
// is how 1.x sent a WorkBuddy user to Claude's `CLAUDE.md` (ADR 0248 §背景).
func hintText(changes []prompt.Change) string {
	head := fmt.Sprintf("（守则已到第 %d 版", rule.Version)
	if note := rule.VersionNote(rule.Version); note != "" {
		head += "：" + sentence(note)
	}
	out := []string{head}
	for _, change := range changes {
		out = append(out, "  "+prompt.FormatChange(change))
	}
	out = append(out, fmt.Sprintf(
		"  运行 skmr self rule check <你的全局记忆文件> 按清单更新；已经是第 %d 版的加 --remember。"+
			"这段守则让 Skill 随叫随到；已有旧版的按差异改并告诉用户，还没有守则的先运行 skmr self rule print 取全文，问用户、备份后再写。）",
		rule.Version))
	return strings.Join(out, "\n")
}

// hintRuns is the seam TestMain closes: a test that runs a command must not write a state file into
// this machine's real config directory — the notice would then be spent on the person's own machine
// by `go test`. Tests about the notice call hintRule directly.
var hintRuns = true

// hintAllow says which commands carry the notice.
//
// **Only commands that use the rule, never the commands that produce or answer for it.** The rule
// text is written into the user's global memory file, so a command whose stdout is that text cannot
// also put a notice on stderr: agent tools merge the two streams, and the notice ends up inside the
// file (found on a real install, 2026-11-27). `self rule` answers for the rule by itself; a notice
// there is redundant as well as unsafe. A map rather than a `switch args[0]`: the command-tree test
// reads the switch shape as dispatch and would demand declarations for these names.
var hintAllow = map[string]bool{
	"skills":  true,
	"skill":   true,
	"run":     true,
	"startup": true,
}

func hintAllowed(args []string) bool {
	if len(args) == 0 {
		return false
	}
	return hintAllow[args[0]]
}

// hintRule prints at most once a day per rule version, until the file is reported applied or the
// person declines that version (ADR 0262).
//
// **Nothing is printed on stdout and nothing changes the command's result.** The state file is
// written after the line, so the same version stays quiet for the rest of the day; it comes back
// tomorrow if neither `--remember` nor `decline` has stopped it. A write failure only means the next
// command may repeat it. An unreadable state file says nothing and spends nothing: the notice is
// about a version, not a guess.
func hintRule(dir string) {
	st, _, err := rule.LoadLocalState(dir)
	if err != nil {
		// A read error (permissions, a directory) still says nothing; a parse error is
		// already a fresh state (see rule.LoadLocalState).
		return
	}
	now := time.Now()
	if !rule.HintDue(st, rule.Version, now) {
		return
	}
	fmt.Fprintln(os.Stderr, hintText(prompt.LineDiff(rule.Version-1, rule.Version)))
	rule.MarkNotified(dir, rule.Version, now)
}

// sentence ends a note with one full stop, so the line reads as prose rather than two fragments.
func sentence(text string) string {
	if text == "" {
		return ""
	}
	if last := []rune(text); last[len(last)-1] == '。' {
		return text
	}
	return text + "。"
}
