package rule

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/skillmasterai/skillmaster-cli/internal/prompt"
)

func write(t *testing.T, path string, content []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
}

// **The six words agents and docs already use** (ADR 0249): `self rule check` answers with them,
// and the exit code is the other half of the answer.
func TestCheckPathAnswersTheSixStates(t *testing.T) {
	dir := t.TempDir()
	current := filepath.Join(dir, "current.md")
	write(t, current, Block())
	stale := filepath.Join(dir, "stale.md")
	write(t, stale, legacyBlocks[0])
	edited := filepath.Join(dir, "edited.md")
	write(t, edited, []byte("SkillMaster 守则：\n我改了一行。\n"))
	notes := filepath.Join(dir, "notes.md")
	write(t, notes, []byte("我自己的笔记，从来没有守则。\n"))
	mdc := filepath.Join(dir, "rule.mdc")
	write(t, mdc, Block())
	frontmatter := filepath.Join(dir, "loaded.mdc")
	write(t, frontmatter, []byte("---\ndescription: r\nalwaysApply: true\n---\n"+string(Block())+"x\n"))

	cases := []struct{ name, path, want, detail string }{
		{"current", current, "present", ""},
		{"legacy", stale, "legacy", "旧版守则"},
		{"edited", edited, "modified", "无法判断"},
		{"never had the rule", notes, "absent", "没有 SkillMaster 守则"},
		{"no frontmatter", mdc, "ignored", "frontmatter"},
		{"frontmatter", frontmatter, "present", ""},
		{"missing", filepath.Join(dir, "nope.md"), "absent", "不存在"},
	}
	for _, tc := range cases {
		got, detail := CheckPath(tc.path)
		if got != tc.want {
			t.Errorf("%s: state = %q, want %q", tc.name, got, tc.want)
		}
		if tc.detail != "" && !strings.Contains(detail, tc.detail) {
			t.Errorf("%s: detail = %q, want it to mention %q", tc.name, detail, tc.detail)
		}
	}
}

// **Every shipped form answers "legacy", not "modified".** The table is the only record of the
// bytes older releases wrote; losing an entry sends a machine with that rule to rewrite a file
// that is merely stale.
func TestCheckPathRecognisesEveryLegacyBlock(t *testing.T) {
	dir := t.TempDir()
	for i, block := range legacyBlocks {
		path := filepath.Join(dir, "legacy.md")
		write(t, path, block)
		if state, detail := CheckPath(path); state != "legacy" {
			t.Errorf("legacyBlocks[%d]: state = %q (%s), want legacy", i, state, detail)
		}
	}
}

// **1.10.0 shipped v3 with `skmr login`; 1.10.1 replaces it.** The marker pins that entry: without
// it, every 1.10.0 machine would be told its rule was edited.
func TestTheRuleShippedIn1100IsRegisteredAsLegacy(t *testing.T) {
	for _, block := range legacyBlocks {
		if strings.Contains(string(block), "自己运行 `skmr login`") {
			return
		}
	}
	t.Error("the rule shipped as 1.10.0 (with `skmr login`) is not in legacyBlocks")
}

// **A .mdc without frontmatter is unreadable whatever its bytes say.** Answering "被改过" would
// send the agent to rewrite the text; the missing piece is the frontmatter.
func TestCheckPathCallsAnyFrontmatterlessMdcUnreadable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "edited.mdc")
	write(t, path, []byte("SkillMaster 守则：\n我改过的一段。\n"))
	if state, _ := CheckPath(path); state != "ignored" {
		t.Errorf("state = %q, want ignored", state)
	}
}

// **A file inside a Git repository is project-level, and this command does not judge it.**
func TestCheckPathRefusesAProjectLevelFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "CLAUDE.md")
	write(t, path, Block())
	if state, detail := CheckPath(path); state != "unmanaged" || !strings.Contains(detail, "项目级") {
		t.Errorf("state = %q, detail = %q; want unmanaged/项目级", state, detail)
	}
}

// **A dotfiles checkout at `$HOME` is still the user level.** The walk stops at home before looking
// for `.git`; otherwise every default file would become "project-level" and no rule could be
// written.
func TestCheckPathTreatsHomeItselfAsUserLevel(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("HOME semantics differ")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".claude", "CLAUDE.md")
	write(t, path, Block())
	if state, detail := CheckPath(path); state != "present" {
		t.Errorf("state = %q (%s), want present", state, detail)
	}
	// A trailing separator is the same directory.
	t.Setenv("HOME", home+string(os.PathSeparator))
	if state, _ := CheckPath(path); state != "present" {
		t.Errorf("state with trailing separator = %q, want present", state)
	}
}

// **A directory symlink into a checkout is project-level.** GNU stow puts `~/.claude` there; the
// typed path does not show a repository, the resolved one does.
func TestCheckPathResolvesADirectorySymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need a privilege on Windows")
	}
	root := t.TempDir()
	repo := filepath.Join(root, "dotfiles")
	write(t, filepath.Join(repo, ".git", "config"), []byte("[core]\n"))
	write(t, filepath.Join(repo, "claude", "CLAUDE.md"), Block())
	link := filepath.Join(root, ".claude")
	if err := os.Symlink(filepath.Join(repo, "claude"), link); err != nil {
		t.Fatal(err)
	}
	if state, detail := CheckPath(filepath.Join(link, "CLAUDE.md")); state != "unmanaged" {
		t.Errorf("state = %q (%s), want unmanaged", state, detail)
	}
}

// A path in a repository that does not exist yet is still project-level: the answer is "do not
// write here", not "nothing there, go ahead".
func TestCheckPathRefusesANonexistentProjectPath(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "new", "CLAUDE.md")
	if state, _ := CheckPath(missing); state != "unmanaged" {
		t.Errorf("state = %q, want unmanaged", state)
	}
}

// **A current rule beside an old copy is present, but not clean**: the agent may be reading two
// rule sets, and the detail is the only place a count can say so.
func TestCheckPathReportsALeftoverCopy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mixed.md")
	write(t, path, append(append([]byte{}, legacyBlocks[0]...), Block()...))
	state, detail := CheckPath(path)
	if state != "present" {
		t.Fatalf("state = %q, want present", state)
	}
	if !strings.Contains(detail, "旧守则") {
		t.Errorf("detail = %q, want the leftover named", detail)
	}
}

// A symlink is not a file this CLI may judge: which target it points at (and whether that target is
// even on this machine) is the person's arrangement, not the rule's state.
func TestCheckPathRefusesASymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need a privilege on Windows")
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "real.md")
	write(t, target, Block())
	link := filepath.Join(dir, "link.md")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if state, _ := CheckPath(link); state != "unmanaged" {
		t.Errorf("state = %q, want unmanaged", state)
	}
}

// **The point of the line diff.** A v4 file is told exactly one thing: replace the search sentence.
// The other four lines are not repeated, and the v3 login rewrite is not re-offered.
func TestCheckFileTellsV4WhatToChange(t *testing.T) {
	v4, ok := prompt.Text(4)
	if !ok {
		t.Fatal("version 4 is not embedded")
	}
	path := filepath.Join(t.TempDir(), "CLAUDE.md")
	write(t, path, []byte(v4))
	result := CheckFile(path)
	if result.State != "legacy" || result.BaseVersion != 4 {
		t.Fatalf("result = %+v, want legacy at v4", result)
	}
	if len(result.Changes) != 1 {
		t.Fatalf("changes = %+v, want one", result.Changes)
	}
	change := result.Changes[0]
	if change.Kind != "modified" || !strings.Contains(change.New, "skmr skill invoke") {
		t.Errorf("change = %+v, want the search line rewritten", change)
	}
	if !strings.Contains(change.Old, "开始任何任务前") {
		t.Errorf("change.Old = %q, want the v4 search line", change.Old)
	}
}

// **A line the person rewrote is skipped, not overwritten or duplicated.** The file keeps its own
// sentence; the agent is told the update could not find the old one.
func TestCheckFileSkipsAUserEditedLine(t *testing.T) {
	v4, _ := prompt.Text(4)
	edited := strings.Replace(v4, "没有查到就按常规继续。", "我自己的下一步。", 1)
	if edited == v4 {
		t.Fatal("the test did not change the search line")
	}
	path := filepath.Join(t.TempDir(), "CLAUDE.md")
	write(t, path, []byte(edited))
	result := CheckFile(path)
	if result.State != "legacy" || result.BaseVersion != 4 {
		t.Fatalf("result = %+v, want legacy at v4", result)
	}
	if len(result.Changes) != 1 || result.Changes[0].Kind != "skipped" {
		t.Errorf("changes = %+v, want one skipped line", result.Changes)
	}
}

// **A v2 file is told about everything after it** — the login line (once, in its final spelling)
// and the search line — while a deleted line is never one of them.
func TestCheckFileGivesAV2FileEveryLaterChange(t *testing.T) {
	v2, _ := prompt.Text(2)
	path := filepath.Join(t.TempDir(), "CLAUDE.md")
	write(t, path, []byte(v2))
	result := CheckFile(path)
	if result.State != "legacy" || result.BaseVersion != 2 {
		t.Fatalf("result = %+v, want legacy at v2", result)
	}
	if len(result.Changes) != 2 {
		t.Fatalf("changes = %+v, want two (login and search)", result.Changes)
	}
	var loginAdded, search bool
	for _, change := range result.Changes {
		if change.Kind == "added" && strings.Contains(change.New, "`skmr auth login`") {
			loginAdded = true
		}
		if change.Kind == "modified" && strings.Contains(change.New, "skmr skill invoke") {
			search = true
		}
	}
	if !loginAdded || !search {
		t.Errorf("changes = %+v, want the final login line added and the search line", result.Changes)
	}
}

// **The login chain is one skip, not two.** A v2 file with an edited login line would otherwise be
// told to skip the v3 spelling and the v4 spelling of the same sentence.
func TestCheckFileCollapsesTheLoginChainForAnEditedLine(t *testing.T) {
	v4, _ := prompt.Text(4)
	edited := strings.Replace(v4, "自己运行 `skmr auth login`", "自己运行 `my-login`", 1)
	if edited == v4 {
		t.Fatal("the test did not change the login line")
	}
	path := filepath.Join(t.TempDir(), "CLAUDE.md")
	write(t, path, []byte(edited))
	result := CheckFile(path)
	// The edited login line is v4's signature, so v4 cannot be the base; v2 has no login line and
	// all its lines are present.
	if result.State != "legacy" || result.BaseVersion != 2 {
		t.Fatalf("result = %+v, want legacy at v2", result)
	}
	skipped, modified := 0, 0
	for _, change := range result.Changes {
		switch change.Kind {
		case "skipped":
			skipped++
		case "modified":
			modified++
		}
	}
	if skipped != 1 || modified != 1 {
		t.Errorf("changes = %+v, want one skipped login and one modified search", result.Changes)
	}
}

// **A file that kept only the changed line is not current.** Otherwise an agent that wrote just the
// new sentence would hear "当前" and `--remember` would silence the rest of the rule.
func TestCheckFileDoesNotCallAPartialFileCurrent(t *testing.T) {
	v5 := string(prompt.Block())
	lines := strings.Split(v5, "\n")
	partial := lines[0] + "\n" + lines[2] + "\n" // heading + the changed search line
	path := filepath.Join(t.TempDir(), "CLAUDE.md")
	write(t, path, []byte(partial))
	if result := CheckFile(path); result.State == "present" {
		t.Errorf("a partial file was called current: %+v", result)
	}
}

// **One missing line in a current file is named, not hidden.** It may be the person's deletion (the
// file is still current) or a torn write; the agent gets the line so it can decide.
func TestCheckFileNamesTheOneMissingCurrentLine(t *testing.T) {
	v5 := string(prompt.Block())
	lines := strings.Split(v5, "\n")
	kept := append([]string{}, lines[:len(lines)-2]...) // drop the last rule line; keep the heading
	path := filepath.Join(t.TempDir(), "CLAUDE.md")
	write(t, path, []byte(strings.Join(kept, "\n")))
	result := CheckFile(path)
	if result.State != "present" {
		t.Fatalf("result = %+v, want present", result)
	}
	if len(result.Missing) != 1 || !strings.Contains(result.Missing[0], "闲聊") {
		t.Errorf("Missing = %q, want the deleted line named", result.Missing)
	}
}

// **Three edits in an older version is too far.** Two are the person's touch-ups; three no longer
// identify the version confidently, and the agent is sent to review the file instead of applying a
// diff anchored on a guess.
func TestCheckFileRefusesAHalfEditedOldVersion(t *testing.T) {
	v4, _ := prompt.Text(4)
	edited := strings.Replace(v4, "涉及个人隐私的查询", "涉及隐私的查询", 1)
	edited = strings.Replace(edited, "闲聊、常识问答", "闲聊和常识", 1)
	edited = strings.Replace(edited, "要新建/修改/发布/共享/删除 skill 时", "要改 skill 时", 1)
	if edited == v4 {
		t.Fatal("the test did not change three lines")
	}
	path := filepath.Join(t.TempDir(), "CLAUDE.md")
	write(t, path, []byte(edited))
	result := CheckFile(path)
	if result.State != "modified" {
		t.Errorf("result = %+v, want modified", result)
	}
}

// **A heavily edited later file is not the first version.** The first version is identified by a
// majority, but a file carrying the login line (even rewritten) came from a later version; anchoring
// it at v2 would re-offer the login line beside the person's own.
func TestCheckFileDoesNotAnchorAnEditedLaterFileAtV2(t *testing.T) {
	v5 := string(prompt.Block())
	edited := strings.Replace(v5, "用 `skmr skill invoke <地址>` 加载正文后再做", "用别的方式加载", 1)
	edited = strings.Replace(edited, "自己运行 `skmr auth login`", "自己运行 `skmr auth login --web`", 1)
	edited = strings.Replace(edited, "涉及个人隐私的查询", "涉及隐私的查询", 1)
	if edited == v5 {
		t.Fatal("the test did not change three lines")
	}
	path := filepath.Join(t.TempDir(), "CLAUDE.md")
	write(t, path, []byte(edited))
	result := CheckFile(path)
	if result.State == "legacy" && result.BaseVersion == 2 {
		t.Errorf("an edited v5 file was anchored at v2: %+v", result)
	}
}

// **The oldest version has no predecessor, so its signature is its whole text.** A majority plus the
// heading must still identify it after two user edits; otherwise the machines that most need the
// update are sent to rewrite the whole file.
func TestCheckFileRecognisesAV2FileWithTwoUserEdits(t *testing.T) {
	v2, _ := prompt.Text(2)
	edited := strings.Replace(v2, "涉及个人隐私的查询", "涉及隐私的查询", 1)
	edited = strings.Replace(edited, "闲聊、常识问答", "闲聊和常识", 1)
	if edited == v2 {
		t.Fatal("the test did not change two lines")
	}
	path := filepath.Join(t.TempDir(), "CLAUDE.md")
	write(t, path, []byte(edited))
	result := CheckFile(path)
	if result.State != "legacy" || result.BaseVersion != 2 {
		t.Fatalf("result = %+v, want legacy at v2", result)
	}
	if len(result.Changes) != 2 {
		t.Errorf("changes = %+v, want the login add and the search rewrite", result.Changes)
	}
}

// **Two edits in an older version still identify that version.** The old base is only a starting
// point for the diff; sending a customised v4 file to 「无法判断」 would ask the agent to rewrite
// lines the person deliberately changed.
func TestCheckFileRecognisesAnOldVersionWithTwoUserEdits(t *testing.T) {
	v4, _ := prompt.Text(4)
	edited := strings.Replace(v4, "涉及个人隐私的查询", "涉及隐私的查询", 1)
	edited = strings.Replace(edited, "闲聊、常识问答", "闲聊和常识", 1)
	if edited == v4 {
		t.Fatal("the test did not change two lines")
	}
	path := filepath.Join(t.TempDir(), "CLAUDE.md")
	write(t, path, []byte(edited))
	result := CheckFile(path)
	if result.State != "legacy" || result.BaseVersion != 4 {
		t.Fatalf("result = %+v, want legacy at v4", result)
	}
	if len(result.Changes) != 1 || result.Changes[0].Kind != "modified" {
		t.Errorf("changes = %+v, want only the search line", result.Changes)
	}
}

// **User-added lines do not make a file old.** The v5 text is a substring, so the file is current;
// the person's own sentences stay exactly where they are.
func TestCheckFileTreatsUserAddedLinesAsCurrent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "CLAUDE.md")
	write(t, path, append(append([]byte{}, prompt.Block()...), []byte("我自己的补充。\n")...))
	result := CheckFile(path)
	if result.State != "present" || len(result.Changes) != 0 {
		t.Errorf("result = %+v, want present with no changes", result)
	}
}

func TestFileHasRuleNeedsTheEditorToReadIt(t *testing.T) {
	dir := t.TempDir()
	with := filepath.Join(dir, "a.mdc")
	write(t, with, []byte("---\nalwaysApply: true\n---\n"+string(Block())))
	without := filepath.Join(dir, "b.mdc")
	write(t, without, Block())
	if !FileHasRule(with) {
		t.Error("a .mdc with frontmatter and the block was not counted")
	}
	if FileHasRule(without) {
		t.Error("a .mdc without frontmatter was counted")
	}
	if FileHasRule(filepath.Join(dir, "missing.md")) {
		t.Error("a missing file was counted")
	}
}

// **Only a leading `~` is expanded.** A path in the middle is a path, not a template.
func TestExpandPathExpandsOnlyTheFront(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	got, err := ExpandPath("~/.claude/CLAUDE.md")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, ".claude", "CLAUDE.md"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	relative, err := ExpandPath("a/~/b")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(relative, filepath.Join("a", "~", "b")) {
		t.Errorf("a `~` in the middle was expanded: %q", relative)
	}
}

// The server accepts a slug; a person types a name.
func TestNormalizeAgent(t *testing.T) {
	cases := map[string]string{
		"Claude Code": "claude-code",
		"  cursor ":   "cursor",
		"":            "unknown",
		"!!!":         "unknown",
		"Codex":       "codex",
	}
	for in, want := range cases {
		if got := NormalizeAgent(in); got != want {
			t.Errorf("NormalizeAgent(%q) = %q, want %q", in, got, want)
		}
	}
}
