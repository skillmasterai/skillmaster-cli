package rule

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/skillmasterai/skillmaster-cli/internal/prompt"
)

// ExpandPath turns a typed path into an absolute one.
//
// **Only `~` is expanded, and only at the front.** The value is what the person typed; a shell that
// already expanded it hands over the absolute form, and anything else is a path, not a template.
func ExpandPath(path string) (string, error) {
	// **Backslash after `~` on Windows only.** A path typed there, or by an agent quoting one, is
	// `~\.codex\AGENTS.md`; `filepath.Abs` would treat the `~` as a directory name.
	if runtime.GOOS == "windows" && strings.HasPrefix(path, `~\`) {
		path = "~/" + strings.TrimPrefix(path, `~\`)
	}
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("找不到用户主目录：%w", err)
		}
		path = filepath.Join(home, strings.TrimPrefix(path, "~"))
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return abs, nil
}

// FileHasRule reports whether path carries the current rule the editor will actually read.
//
// **It follows a symlink, as v94's default-path answer did.** A dotfiles layout
// (`~/.claude/CLAUDE.md` -> `~/dotfiles/CLAUDE.md`) is read by the editor exactly like a regular
// file; the coverage answer is about what the editor sees, not about where the bytes live.
//
// **A Cursor rule file the editor ignores is not coverage.** `.mdc` without frontmatter is loaded by
// nothing, so the block being there would report a rule the agent never sees.
// **Exact bytes, on purpose.** `self rule check` may call a file with one deleted line current
// (the person's edit, named in its output); coverage asks whether the whole current rule is there,
// so a partial block is not coverage. The two answer different questions and must not be merged.
func FileHasRule(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	blob, err := os.ReadFile(path)
	if err != nil || !containsBlock(blob) {
		return false
	}
	return mdcNotice(path, blob) == ""
}

// PathIsManageable reports whether path is a file the CLI may read as an instruction file: a
// missing path counts, a regular file counts, and anything else — a symlink, a directory, a socket —
// does not.
func PathIsManageable(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return true
	}
	return info.Mode().IsRegular()
}

// Change is one line an agent has to write, skip, or replace in its own file.
//
// **`skipped` is not a failure.** It means the line the update wants is not the line in the file —
// the person wrote their own version, or deleted it. Telling the agent to add it again would either
// duplicate a line or overwrite the person's words.
type Change struct {
	Kind string // "added" / "modified" / "skipped"
	Old  string // empty for added
	New  string
}

// CheckResult is everything `self rule check` needs to say about one file.
type CheckResult struct {
	State       string
	Detail      string
	BaseVersion int
	Changes     []Change
	// Missing is a current version's lines that are not in the file. **Reported, not refused**:
	// a deleted line may be the person's own edit, and `--remember` must still be able to stop the
	// notice; naming it keeps a torn write from passing as a clean file in silence.
	Missing []string
}

// CheckPath answers one file's state. Kept for callers that need only the word and the detail.
func CheckPath(path string) (string, string) {
	result := CheckFile(path)
	return result.State, result.Detail
}

// CheckFile answers one file's state for `skmr self rule check`.
//
// The states are the ones `install --check` reported before 1.10.1, because agents and docs already use
// their words: present / legacy / ignored / absent / modified / unmanaged.
func CheckFile(path string) CheckResult {
	abs, err := ExpandPath(path)
	if err != nil {
		return CheckResult{State: "absent", Detail: err.Error()}
	}
	if !PathIsManageable(abs) {
		return CheckResult{State: "unmanaged", Detail: "路径是符号链接或不是普通文件"}
	}
	// **A file inside a Git repository is project-level, and this command does not judge it**
	// (ADR 0249 §后果; the words `self rule check --help` promises). The home directory itself is
	// excluded: a dotfiles checkout makes `~` a repository, and `~/.claude/CLAUDE.md` there is still
	// the person's user-level file.
	if projectLevel(abs) {
		return CheckResult{State: "unmanaged", Detail: "在 Git 仓库里：项目级文件"}
	}
	blob, err := os.ReadFile(abs)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return CheckResult{State: "absent", Detail: "文件不存在"}
	case err != nil:
		return CheckResult{State: "absent", Detail: err.Error()}
	case mdcNotice(abs, blob) != "":
		// **The editor reads none of it, whatever the bytes say.** Checking for the rule first
		// would answer 「被改过」 about a file Cursor ignores entirely, and send the agent to rewrite
		// the text instead of adding frontmatter.
		return CheckResult{State: "ignored", Detail: mdcNotice(abs, blob)}
	case containsBlock(blob):
		result := CheckResult{State: "present", BaseVersion: prompt.LatestVersion}
		if _, _, leftover := legacySpanOutside(blob, Block()); leftover {
			result.Detail = "旁边还有一段旧守则"
		}
		return result
	}
	lines := fileLines(blob)
	if base, missing, ok := identifyBase(lines); ok {
		if base >= prompt.LatestVersion {
			return CheckResult{State: "present", BaseVersion: base, Missing: missing}
		}
		return CheckResult{State: "legacy", BaseVersion: base, Changes: changesFor(base, lines)}
	}
	if headingOutsideLegacy(blob) {
		return CheckResult{State: "modified", Detail: "无法判断是哪一版；先看全文，和用户确认后替换或合并"}
	}
	if legacyBlockIndex(blob) != nil {
		return CheckResult{State: "legacy", Detail: "旧版守则（早于第 2 版）；先看全文"}
	}
	// **A file that never carried the rule is not "edited".** The person may have a notes file
	// where the agent is about to write; telling them 「守则被改过或删掉了」 invents a history.
	return CheckResult{State: "absent", Detail: "文件里没有 SkillMaster 守则"}
}

// identifyBase finds the newest version whose signature lines are all in the file, and the lines of
// that version the file does not carry.
//
// **Exact signature lines, not a similarity score.** A version is the base only when the lines it is
// known for are literally there; a fuzzy score made a file with an edited line look like the next
// version, and that would let `--remember` silence an update the file never received. A lower version
// is a safe answer: the diff from it includes the edited line, and `changesFor` skips it.
func identifyBase(lines []string) (int, []string, bool) {
	present := lineSet(lines)
	versions := prompt.Versions()
	firstNumber := 0
	if len(versions) > 0 {
		firstNumber = versions[0].Number
	}
	// **Lines the first version has that a later version rewrote, and lines a later version added.**
	// The first version predates the additions; a file carrying one (even rewritten) looks derived
	// from a later version, and then it must still carry the first version's rewritten line.
	firstAdded := make([]string, 0)
	firstChanged := make([]string, 0)
	if len(versions) > 0 {
		firstLines := lineSet(fileLines([]byte(versions[0].Text)))
		if len(versions) > 1 {
			for _, change := range prompt.LineDiff(versions[0].Number, versions[1].Number) {
				if change.Kind == prompt.Added {
					firstAdded = append(firstAdded, change.New)
				}
			}
		}
		for _, change := range prompt.LineDiff(firstNumber, prompt.LatestVersion) {
			if change.Kind != prompt.Modified {
				continue
			}
			if _, ok := firstLines[change.Old]; ok {
				firstChanged = append(firstChanged, change.Old)
			}
		}
	}
	base := 0
	var baseMissing []string
	for _, version := range versions {
		signature := prompt.Signature(version.Number)
		if len(signature) == 0 {
			continue
		}
		text, ok := prompt.Text(version.Number)
		if !ok {
			continue
		}
		versionLines := fileLines([]byte(text))
		matched := 0
		for _, line := range signature {
			if _, ok := present[line]; ok {
				matched++
			}
		}
		// **The first version has no predecessor to diff against, so its signature is its whole
		// text.** Requiring every line would make one user edit unrecognisable — and the oldest
		// machines are exactly the ones this update exists for. A majority plus the heading is
		// enough to know the file came from there; every later version still needs its signature.
		if version.Number == firstNumber {
			if matched*2 <= len(signature) || len(versionLines) == 0 || !presentLine(present, versionLines[0]) {
				continue
			}
			// A later version's added line is the discriminator the first version lacks. If the
			// file carries one (the login instruction, even edited), it is a later-version file
			// only when the first version's rewritten line is gone; a v4 file with an edited login
			// line still has the old search line and stays at v2.
			if anyLineSimilar(firstAdded, lines) && !allPresent(present, firstChanged) {
				continue
			}
		} else if matched != len(signature) {
			continue
		}
		var missingLines []string
		for _, line := range versionLines {
			if _, ok := present[line]; !ok {
				missingLines = append(missingLines, line)
			}
		}
		// **The current version gets one missing line; an older one gets two.** A current file may
		// have one line the person deleted or rewrote, and the detail names it; two or more is a
		// partial write, not a current file. An older base only starts the diff, so two user edits
		// there must not send the file to 「无法判断」; three or more is treated as too far from that
		// version to apply its diff safely.
		limit := 1
		if version.Number < prompt.LatestVersion {
			limit = 2
		}
		if len(missingLines) > limit || len(versionLines)-len(missingLines) < 2 {
			continue
		}
		base, baseMissing = version.Number, missingLines // ascending: the newest complete-enough wins
	}
	if base == 0 {
		return 0, nil, false
	}
	return base, baseMissing, true
}

// presentLine is the set lookup spelled once, so the first-version heading check reads like the rest.
func presentLine(present map[string]struct{}, line string) bool {
	_, ok := present[line]
	return ok
}

// changesFor turns the version diff into what this file still needs.
func changesFor(base int, lines []string) []Change {
	present := lineSet(lines)
	out := make([]Change, 0)
	// **A line added by an older version and rewritten by a newer one is one instruction, not two.**
	// A v2 file never saw the v3 login line; telling it to add that line and then replace it would
	// make the agent write a sentence it immediately rewrites. `addedAt` remembers where the add is
	// so the rewrite can collapse into it.
	addedAt := make(map[string]int)
	skippedAt := make(map[string]int)
	for _, change := range prompt.LineDiff(base, prompt.LatestVersion) {
		switch change.Kind {
		case prompt.Added:
			if _, ok := present[change.New]; ok {
				continue
			}
			// **A similar line means the person already wrote this in their own words.** Adding the
			// standard sentence beside it duplicates the rule; skip and say so.
			if similarToAny(change.New, lines) {
				skippedAt[change.New] = len(out)
				out = append(out, Change{Kind: "skipped", New: change.New})
				continue
			}
			addedAt[change.New] = len(out)
			out = append(out, Change{Kind: "added", New: change.New})
		case prompt.Modified:
			if _, ok := present[change.New]; ok {
				continue
			}
			if _, ok := present[change.Old]; ok {
				out = append(out, Change{Kind: "modified", Old: change.Old, New: change.New})
				continue
			}
			// **A line added or skipped by an older version and rewritten by a newer one is one
			// instruction.** Otherwise a v2 file with an edited login line gets the same skip twice,
			// once for the v3 spelling and once for the v4 spelling.
			if index, ok := addedAt[change.Old]; ok {
				out[index].New = change.New
				delete(addedAt, change.Old)
				addedAt[change.New] = index
				continue
			}
			if index, ok := skippedAt[change.Old]; ok {
				out[index].New = change.New
				delete(skippedAt, change.Old)
				skippedAt[change.New] = index
				continue
			}
			if similarToAny(change.New, lines) || similarToAny(change.Old, lines) {
				skippedAt[change.New] = len(out)
				out = append(out, Change{Kind: "skipped", Old: change.Old, New: change.New})
				continue
			}
			// Neither sentence is in the file and the old one was never offered: this is a new line
			// from the file's point of view.
			addedAt[change.New] = len(out)
			out = append(out, Change{Kind: "added", New: change.New})
		}
	}
	return out
}

func similarToAny(line string, lines []string) bool {
	for _, candidate := range lines {
		if prompt.Similar(line, candidate) {
			return true
		}
	}
	return false
}

// anyLineSimilar reports whether one of `wanted` is close to one of `lines`.
func anyLineSimilar(wanted, lines []string) bool {
	for _, line := range wanted {
		if similarToAny(line, lines) {
			return true
		}
	}
	return false
}

// allPresent reports whether every wanted line is in the set. An empty list is vacuously true.
func allPresent(present map[string]struct{}, wanted []string) bool {
	for _, line := range wanted {
		if _, ok := present[line]; !ok {
			return false
		}
	}
	return true
}

func fileLines(blob []byte) []string {
	out := make([]string, 0)
	for _, line := range strings.Split(string(blob), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

func lineSet(lines []string) map[string]struct{} {
	out := make(map[string]struct{}, len(lines))
	for _, line := range lines {
		out[line] = struct{}{}
	}
	return out
}

// projectLevel reports whether abs sits inside a Git repository below the home directory.
//
// **Below home, not at home.** A dotfiles checkout makes `$HOME` itself a repository; the files this
// command is asked about (`~/.claude/CLAUDE.md`) are user-level even then, so the walk stops at home
// before looking for `.git`.
//
// **Resolve what exists before walking.** `~/.claude` is often a symlink into a dotfiles checkout
// (GNU stow); the file lives in a repository even though the typed path does not show one. The
// longest existing prefix is resolved, so that layout is judged as what it is.
func projectLevel(abs string) bool {
	home := ""
	if dir, err := os.UserHomeDir(); err == nil && dir != "" {
		home = filepath.Clean(dir)
	}
	for dir := existingDir(filepath.Dir(abs)); ; dir = filepath.Dir(dir) {
		if home != "" && samePath(dir, home) {
			return false
		}
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
	}
}

// existingDir is the resolved form of dir, or of its nearest ancestor that exists.
func existingDir(dir string) string {
	for {
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			return resolved
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return dir
		}
		dir = parent
	}
}

// samePath compares two directories after resolving links, so a symlinked or trailing-separator
// `$HOME` still equals the home the walk reaches.
func samePath(a, b string) bool {
	if a == b {
		return true
	}
	if runtime.GOOS == "windows" && strings.EqualFold(a, b) {
		return true
	}
	resolvedA, errA := filepath.EvalSymlinks(a)
	resolvedB, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && resolvedA == resolvedB
}

// mdcNotice names the frontmatter problem when a Cursor rule file would be ignored.
func mdcNotice(path string, content []byte) string {
	if !strings.HasSuffix(strings.ToLower(path), ".mdc") || hasFrontmatter(content) {
		return ""
	}
	return "这是 Cursor 的 .mdc 规则文件，却没有 frontmatter（文件开头要有 ---，并写明 alwaysApply: true），Cursor 会忽略它。"
}

// hasFrontmatter reports whether the text opens with a `---` block that is closed later on.
func hasFrontmatter(blob []byte) bool {
	switch {
	case bytes.HasPrefix(blob, []byte("---\n")):
		blob = blob[len("---\n"):]
	case bytes.HasPrefix(blob, []byte("---\r\n")):
		blob = blob[len("---\r\n"):]
	default:
		return false
	}
	return bytes.Contains(blob, []byte("\n---"))
}

// NormalizeAgent turns an agent label into the one shape the report uses.
//
// **The server accepts ASCII slug-like labels, and the docs ask for "the agent's name".** A person
// typing `Claude Code` must not lose coverage to a 400, so the label is folded here.
func NormalizeAgent(agent string) string {
	trimmed := strings.TrimSpace(agent)
	if trimmed == "" {
		return "unknown"
	}
	var out strings.Builder
	for _, r := range strings.ToLower(trimmed) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			out.WriteRune(r)
		case r == ' ' || r == '\t':
			out.WriteByte('-')
		}
		if out.Len() >= 40 {
			break
		}
	}
	slug := strings.Trim(out.String(), "-.")
	if slug == "" {
		return "unknown"
	}
	return slug
}
