package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/skillmasterai/skillmaster-cli/internal/prompt"
	"github.com/skillmasterai/skillmaster-cli/internal/rule"
)

// `install` is deprecated in 1.10.1, and every `prompt` spelling but `print` moved (ADR 0248 §3).
// They still answer — a person or an old script that types one deserves to know where the work
// went — and they write nothing.
func TestTheDeprecatedRuleCommandsExplainThemselves(t *testing.T) {
	dir := isolateConfig(t)
	file := filepath.Join(os.Getenv("HOME"), "CLAUDE.md")
	if err := os.WriteFile(file, []byte("前文\n"+string(prompt.Block())+"后文\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(file)

	cases := map[string][]string{
		"install":          {"install", "--file", file, "--yes"},
		"install --help":   {"install", "--help"},
		"prompt":           {"prompt"},
		"prompt status":    {"prompt", "status"},
		"prompt update":    {"prompt", "update", "--yes"},
		"prompt install":   {"prompt", "install", "--file", file, "--yes"},
		"prompt uninstall": {"prompt", "uninstall", "--file", file, "--yes"},
	}
	for name, args := range cases {
		stdout, stderr, status := runCaptured(t, args...)
		if status != 2 {
			t.Errorf("%s status = %d, want 2", name, status)
		}
		// **The refusal is on stderr, and stdout stays empty**: stdout is where a result goes, and
		// the rule group's only result is the block from `self rule print`.
		if stdout != "" {
			t.Errorf("%s wrote to stdout: %q", name, stdout)
		}
		if !strings.Contains(stderr, "skmr self rule") {
			t.Errorf("%s does not name the successor:\n%s", name, stderr)
		}
		if strings.HasPrefix(name, "install") && !strings.Contains(stderr, "已废弃") {
			t.Errorf("%s does not say it is deprecated:\n%s", name, stderr)
		}
	}

	after, _ := os.ReadFile(file)
	if string(before) != string(after) {
		t.Error("a deprecated command changed the file")
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("HOME"), "AGENTS.md")); !os.IsNotExist(err) {
		t.Error("a deprecated install created a file")
	}
	// **Nothing new appears anywhere.** 1.x wrote `install.json`; a deprecated command that quietly
	// started a record file again would be the same regression in a quieter place.
	for _, name := range []string{"install.json", "prompt.json"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("a deprecated command wrote %s", name)
		}
	}
}

// **The payload is byte-for-byte the block, even on a machine that has never seen the notice.** The
// notice lives on other commands; `self rule print` stdout is what an agent writes into the
// person's global file, so nothing else may share it.
func TestSelfRulePrintWritesOnlyTheBlock(t *testing.T) {
	isolateConfig(t)
	hintRuns = true
	t.Cleanup(func() { hintRuns = false })
	stdout, stderr, status := runCaptured(t, "self", "rule", "print")
	if status != 0 {
		t.Fatalf("status = %d, stderr = %q", status, stderr)
	}
	if stdout != string(rule.Block()) {
		t.Errorf("stdout = %q, want the block", stdout)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
}

// **An old or edited block gets the reason to update.** The ordinary notice is off for the group;
// this is where the agent is already looking at a file that needs the new text.
func TestRuleCheckTellsAnOldFileWhatToChange(t *testing.T) {
	isolateConfig(t)
	v4, ok := prompt.Text(4)
	if !ok {
		t.Fatal("version 4 is not embedded")
	}
	path := filepath.Join(os.Getenv("HOME"), "CLAUDE.md")
	if err := os.WriteFile(path, []byte("前文\n"+v4), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, status := runCaptured(t, "self", "rule", "check", path)
	if status != 1 {
		t.Fatalf("status = %d, stdout = %q", status, stdout)
	}
	for _, want := range []string{"第 4 版", "修改：", "skmr skill invoke"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout = %q, want it to contain %q", stdout, want)
		}
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want the changes on stdout only", stderr)
	}
}

// **A current file with one deleted line says which line is missing.** `--remember` still records:
// the deletion is the person's, and refusing would leave the notice on forever (ADR 0262 §后果).
func TestRuleCheckNamesTheOneMissingCurrentLine(t *testing.T) {
	dir := isolateConfig(t)
	v5 := string(rule.Block())
	lines := strings.Split(v5, "\n")
	path := filepath.Join(os.Getenv("HOME"), "CLAUDE.md")
	if err := os.WriteFile(path, []byte(strings.Join(lines[:len(lines)-2], "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout, _, status := runCaptured(t, "self", "rule", "check", path)
	if status != 0 || !strings.HasPrefix(stdout, "当前") || !strings.Contains(stdout, "缺 1 行") {
		t.Errorf("status = %d, stdout = %q; want current with the missing line named", status, stdout)
	}
	if _, _, status := runCaptured(t, "self", "rule", "check", path, "--remember"); status != 0 {
		t.Errorf("--remember status = %d; want the deletion recorded", status)
	}
	st, _, _ := rule.LoadLocalState(dir)
	if st.AppliedVersion != rule.Version {
		t.Errorf("applied_version = %d, want %d", st.AppliedVersion, rule.Version)
	}
}

// **A customised current file is current.** The person's own words outside the changed lines are
// not an edit that needs fixing; ADR 0249 already said a modified rule is the person's.
func TestRuleCheckTreatsACustomizedCurrentFileAsCurrent(t *testing.T) {
	isolateConfig(t)
	path := filepath.Join(os.Getenv("HOME"), "CLAUDE.md")
	edited := strings.Replace(string(rule.Block()), "闲聊", "其他闲聊", 1)
	if err := os.WriteFile(path, []byte("前文\n"+edited), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout, _, status := runCaptured(t, "self", "rule", "check", path)
	if status != 0 || !strings.HasPrefix(stdout, "当前") {
		t.Errorf("status = %d, stdout = %q; want 当前/0", status, stdout)
	}
}

// **A current file gets no version note.** The note belongs to a file that needs the new text; a
// check that always printed it would teach agents to ignore it.
func TestRuleCheckIsSilentOnACurrentFile(t *testing.T) {
	isolateConfig(t)
	path := filepath.Join(os.Getenv("HOME"), "CLAUDE.md")
	if err := os.WriteFile(path, rule.Block(), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, status := runCaptured(t, "self", "rule", "check", path)
	if status != 0 || !strings.Contains(stdout, "当前") {
		t.Fatalf("status = %d, stdout = %q", status, stdout)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty for a current file", stderr)
	}
}

// The one old spelling that survives, byte for byte: `prompt print` is the same output as
// `self rule print`, from the same embedded file.
func TestPromptPrintStillPrintsTheBlock(t *testing.T) {
	isolateConfig(t)
	fresh := captureStdout(t, func() {
		if err := run(context.Background(), []string{"self", "rule", "print"}); err != nil {
			t.Fatalf("self rule print: %v", err)
		}
	})
	legacy := captureStdout(t, func() {
		if err := run(context.Background(), []string{"prompt", "print"}); err != nil {
			t.Fatalf("prompt print: %v", err)
		}
	})
	if legacy != fresh || fresh != string(prompt.Block()) {
		t.Errorf("prompt print = %q, self rule print = %q, block = %q", legacy, fresh, prompt.Block())
	}
}

// **A file inside a Git repository is project-level.** The published startup skill and the install
// page tell the agent to stop when they see 不管; that answer has to exist.
func TestSelfRuleCheckRefusesAProjectLevelFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "CLAUDE.md")
	if err := os.WriteFile(path, []byte(prompt.Block()), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout, _, status := runCaptured(t, "self", "rule", "check", path)
	if status != 1 || !strings.HasPrefix(stdout, "不管") {
		t.Errorf("status = %d, output = %q; want 不管/1", status, stdout)
	}
}

// The alias is the same command, help included (test-plan T2).
func TestPromptPrintHelpIsTheNewHelp(t *testing.T) {
	isolateConfig(t)
	stdout, _, status := runCaptured(t, "prompt", "print", "--help")
	if status != 0 {
		t.Fatalf("status = %d, want 0", status)
	}
	if !strings.Contains(stdout, "用法：skmr self rule print") {
		t.Errorf("help = %q, want self rule print's page", stdout)
	}
}

// `self rule check` is the agent's read-back: 0 only for the current rule, 1 for every other
// answer, 2 for a usage error (ADR 0249 §后果).
func TestSelfRuleCheckAnswersWithTheState(t *testing.T) {
	dir := t.TempDir()
	current := filepath.Join(dir, "current.md")
	if err := os.WriteFile(current, prompt.Block(), 0o644); err != nil {
		t.Fatal(err)
	}
	edited := filepath.Join(dir, "edited.md")
	if err := os.WriteFile(edited, []byte("SkillMaster 守则：\n我改过的一段。\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	notes := filepath.Join(dir, "notes.md")
	if err := os.WriteFile(notes, []byte("我自己的笔记，从来没有守则。\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mdc := filepath.Join(dir, "rule.mdc")
	if err := os.WriteFile(mdc, prompt.Block(), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		path string
		want int
		word string
	}{
		{current, 0, "当前"},
		{edited, 1, "无法判断"},
		{notes, 1, "没有"},
		{filepath.Join(dir, "missing.md"), 1, "没有"},
		{mdc, 1, "读不到"},
	}
	for _, tc := range cases {
		stdout, _, status := runCaptured(t, "self", "rule", "check", tc.path)
		if status != tc.want {
			t.Errorf("%s status = %d, want %d", tc.path, status, tc.want)
		}
		if !strings.HasPrefix(stdout, tc.word) {
			t.Errorf("%s printed %q, want it to start with %q", tc.path, stdout, tc.word)
		}
	}
	if _, _, status := runCaptured(t, "self", "rule", "check"); status != 2 {
		t.Errorf("no path status = %d, want 2", status)
	}
	if _, _, status := runCaptured(t, "self", "rule", "check", current, current); status != 2 {
		t.Errorf("two paths status = %d, want 2", status)
	}
}

// `decline` is per version, and `--undo` clears it (ADR 0262).
func TestSelfRuleDeclineRecordsTheVersionAndUndoes(t *testing.T) {
	dir := isolateConfig(t)
	if _, _, status := runCaptured(t, "self", "rule", "decline"); status != 0 {
		t.Fatalf("decline status = %d", status)
	}
	st, _, err := rule.LoadLocalState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.DeclinedVersion != rule.Version {
		t.Errorf("declined_version = %d, want %d", st.DeclinedVersion, rule.Version)
	}
	if _, _, status := runCaptured(t, "self", "rule", "decline", "--undo"); status != 0 {
		t.Fatalf("undo status = %d", status)
	}
	st, _, err = rule.LoadLocalState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.DeclinedVersion != 0 {
		t.Errorf("declined_version = %d after undo, want 0", st.DeclinedVersion)
	}
}

// **`--remember` records an application, and refuses a file that still needs work.** The refusal is
// the whole command: recording early is the old one-shot bug with a new spelling.
func TestSelfRuleRememberRequiresAnAppliedFile(t *testing.T) {
	dir := isolateConfig(t)
	current := filepath.Join(os.Getenv("HOME"), "current.md")
	if err := os.WriteFile(current, rule.Block(), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, status := runCaptured(t, "self", "rule", "check", current, "--remember"); status != 0 {
		t.Fatalf("remember on a current file status = %d", status)
	}
	st, _, err := rule.LoadLocalState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.AppliedVersion != rule.Version {
		t.Errorf("applied_version = %d, want %d", st.AppliedVersion, rule.Version)
	}

	v4, _ := prompt.Text(4)
	old := filepath.Join(os.Getenv("HOME"), "old.md")
	if err := os.WriteFile(old, []byte(v4), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout, _, status := runCaptured(t, "self", "rule", "check", old, "--remember")
	if status != 1 || !strings.Contains(stdout, "还有 1 行没更新") {
		t.Errorf("status = %d, stdout = %q; want the refusal", status, stdout)
	}
	st, _, _ = rule.LoadLocalState(dir)
	if st.AppliedVersion != rule.Version {
		t.Errorf("a refused --remember moved applied_version to %d", st.AppliedVersion)
	}
}

// **The CLI reads the file and nothing else.** Check, remember, decline and undo change only
// `rule-state.json`; the person's file is byte-for-byte what it was.
func TestRuleCommandsDoNotWriteTheUserFile(t *testing.T) {
	isolateConfig(t)
	v4, _ := prompt.Text(4)
	path := filepath.Join(os.Getenv("HOME"), "CLAUDE.md")
	if err := os.WriteFile(path, []byte("前文\n"+v4), 0o644); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	beforeInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"self", "rule", "check", path},
		{"self", "rule", "check", path, "--remember"},
		{"self", "rule", "decline"},
		{"self", "rule", "decline", "--undo"},
	} {
		_, _, _ = runCaptured(t, args...)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Error("a rule command changed the user's file")
	}
	afterInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !beforeInfo.ModTime().Equal(afterInfo.ModTime()) {
		t.Error("a rule command touched the user's file")
	}
	// **No backup or temporary file beside it.** The CLI's only write is `rule-state.json` in the
	// config directory; a `.bak` here would mean something rewrote the user's file.
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.Contains(name, ".bak") || strings.HasSuffix(name, ".tmp") || strings.HasSuffix(name, "~") {
			t.Errorf("a rule command left %s beside the user's file", name)
		}
	}
}

// **A current block with an old copy beside it is not finished.** `--remember` must not silence a
// file that still tells its reader two different rules.
func TestSelfRuleRememberRefusesALeftoverCopy(t *testing.T) {
	dir := isolateConfig(t)
	path := filepath.Join(os.Getenv("HOME"), "mixed.md")
	oneLiner := "**铁律：任何任务都先调用 SkillMaster 这个 skill，照它的要求做；拿不准就调用，不要自己猜。" +
		"别因为「这次很简单」「手边有现成工具」「刚才已经加载过」跳过。**\n"
	content := append([]byte(oneLiner), rule.Block()...)
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	stdout, _, status := runCaptured(t, "self", "rule", "check", path, "--remember")
	if status != 1 || !strings.Contains(stdout, "旁边还有一段旧守则") {
		t.Errorf("status = %d, stdout = %q; want the leftover refused", status, stdout)
	}
	st, _, _ := rule.LoadLocalState(dir)
	if st.AppliedVersion != 0 {
		t.Errorf("applied_version = %d, want 0", st.AppliedVersion)
	}
}

// **A pre-v2 one-liner has no diff to apply, so `--remember` must refuse it.** Recording it would
// silence the notice while the file still carries the retired instruction.
func TestSelfRuleRememberRefusesAPreV2OneLiner(t *testing.T) {
	dir := isolateConfig(t)
	path := filepath.Join(os.Getenv("HOME"), "old.md")
	oneLiner := "**铁律：任何任务都先调用 SkillMaster 这个 skill，照它的要求做；拿不准就调用，不要自己猜。" +
		"别因为「这次很简单」「手边有现成工具」「刚才已经加载过」跳过。**\n"
	if err := os.WriteFile(path, []byte(oneLiner), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, status := runCaptured(t, "self", "rule", "check", path, "--remember")
	if status != 1 {
		t.Errorf("status = %d, want 1", status)
	}
	st, _, _ := rule.LoadLocalState(dir)
	if st.AppliedVersion != 0 {
		t.Errorf("applied_version = %d, want 0", st.AppliedVersion)
	}
}

// A file whose only remaining change is the person's own word is recorded, with the skip named.
func TestSelfRuleRememberAcceptsOnlySkippedLines(t *testing.T) {
	dir := isolateConfig(t)
	v4, _ := prompt.Text(4)
	edited := strings.Replace(v4, "没有查到就按常规继续。", "我自己的下一步。", 1)
	path := filepath.Join(os.Getenv("HOME"), "edited.md")
	if err := os.WriteFile(path, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout, _, status := runCaptured(t, "self", "rule", "check", path, "--remember")
	if status != 0 || !strings.Contains(stdout, "剩下的都是你改过的行") {
		t.Errorf("status = %d, stdout = %q; want the skip to be recorded", status, stdout)
	}
	st, _, _ := rule.LoadLocalState(dir)
	if st.AppliedVersion != rule.Version {
		t.Errorf("applied_version = %d, want %d", st.AppliedVersion, rule.Version)
	}
}
