// Rule versions and the line-level differences between them.
//
// **The block is versioned because a machine may carry any earlier one.** `block.md` is the text
// this binary carries; `history/vN.md` are the texts earlier releases carried. The updater tells an
// agent what changed, and `self rule check` tells it what its own file is missing — both need the
// older texts, not only the current one.
//
// **Snapshots are source, not generated.** A rule version is a decision, and the bytes a release
// shipped are the evidence for it; deriving them from a diff would make the record circular.
package prompt

import (
	"embed"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// LatestVersion is the rule version this binary carries.
//
// **It changes only when the text changes in substance** (ADR 0242): a typo or a rephrasing is not a
// new rule, and bumping it would ask every machine to update for nothing. `rule.Version` is this
// number — one home, so a snapshot cannot silently disagree with the constant the commands print.
const LatestVersion = 5

//go:embed history/*.md
var historyFS embed.FS

// Version is one rule text and the number the product calls it.
type Version struct {
	Number int
	Text   string
}

// ChangeKind is what happened to a line between two versions.
type ChangeKind int

const (
	// Added is a line the later version introduced.
	Added ChangeKind = iota
	// Modified is a line that replaced a similar one. The deletion half is not reported: removing
	// a line is the product's change, and a user's file is not rewritten for it.
	Modified
)

// Change is one line an update asks an agent to write.
//
// Old is empty for Added. For Modified it is the line the previous version carried, so the agent
// can find it in the user's file and replace only that line.
type Change struct {
	Kind ChangeKind
	Old  string
	New  string
}

var (
	versionsOnce sync.Once
	versions     []Version
)

// Versions returns every text this product has carried, oldest first, ending with the current one.
//
// A copy: callers sort and filter it, and mutating the package's slice would change what every later
// caller sees.
func Versions() []Version {
	versionsOnce.Do(loadVersions)
	out := make([]Version, len(versions))
	copy(out, versions)
	return out
}

func loadVersions() {
	entries, err := historyFS.ReadDir("history")
	if err != nil {
		panic("prompt: history is not embedded: " + err.Error())
	}
	listed := make([]Version, 0, len(entries)+1)
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasPrefix(name, "v") || !strings.HasSuffix(name, ".md") {
			continue
		}
		number, parseErr := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(name, "v"), ".md"))
		if parseErr != nil || number <= 0 {
			panic("prompt: history file " + name + " does not name a version")
		}
		// **A snapshot is an older text, never the current one.** A history file at or above the
		// current version would give `Versions()` two entries with one number; the current text is
		// `block.md` and must stay the only copy of it.
		if number >= LatestVersion {
			panic("prompt: history file " + name + " is not older than block.md")
		}
		blob, readErr := historyFS.ReadFile(path.Join("history", name))
		if readErr != nil {
			panic("prompt: read " + name + ": " + readErr.Error())
		}
		listed = append(listed, Version{Number: number, Text: string(Normalise(blob))})
	}
	listed = append(listed, Version{Number: LatestVersion, Text: string(embedded)})
	sort.Slice(listed, func(i, j int) bool { return listed[i].Number < listed[j].Number })
	versions = listed
}

// Text returns one version's text, or false when this build does not carry it.
func Text(version int) (string, bool) {
	for _, candidate := range Versions() {
		if candidate.Number == version {
			return candidate.Text, true
		}
	}
	return "", false
}

// Signature returns the lines a version introduced or modified relative to the one before it.
//
// **Not every line of the version.** A file is judged against the lines that version is *known for*;
// the unchanged ones belong to every version and would make two versions look equally likely.
func Signature(version int) []string {
	changes := LineDiff(version-1, version)
	out := make([]string, 0, len(changes))
	for _, change := range changes {
		out = append(out, change.New)
	}
	return out
}

// LineDiff returns the added and modified lines between two versions, in the later version's order.
//
// **Only forward and only known versions.** A `to` this build does not carry returns nil, not an
// error the caller has to handle: an inferred diff would be a guess. A `from` before the first
// version has no previous text, so the first version is reported as all additions.
func LineDiff(from, to int) []Change {
	lines := make(map[int][]string)
	for _, version := range Versions() {
		lines[version.Number] = nonEmptyLines(version.Text)
	}
	if _, ok := lines[to]; !ok {
		return nil
	}
	out := make([]Change, 0)
	for version := from + 1; version <= to; version++ {
		current, ok := lines[version]
		if !ok {
			continue
		}
		previous := lines[version-1] // nil before the first version: every line is new
		out = append(out, diffLines(previous, current)...)
	}
	return out
}

// diffLines is one version's step: lines that appeared, paired with the lines they replaced when
// they are similar enough to be a rewrite rather than an unrelated addition.
func diffLines(previous, current []string) []Change {
	inPrevious := make(map[string]struct{}, len(previous))
	for _, line := range previous {
		inPrevious[line] = struct{}{}
	}
	inCurrent := make(map[string]struct{}, len(current))
	for _, line := range current {
		inCurrent[line] = struct{}{}
	}
	removed := make([]string, 0)
	for _, line := range previous {
		if _, still := inCurrent[line]; !still {
			removed = append(removed, line)
		}
	}
	used := make([]bool, len(removed))
	out := make([]Change, 0)
	for _, line := range current {
		if _, already := inPrevious[line]; already {
			continue
		}
		best, bestScore := -1, 0.0
		for i, old := range removed {
			if used[i] {
				continue
			}
			if score := similarity(old, line); score > bestScore {
				best, bestScore = i, score
			}
		}
		if best >= 0 && bestScore >= 0.5 {
			used[best] = true
			out = append(out, Change{Kind: Modified, Old: removed[best], New: line})
			continue
		}
		out = append(out, Change{Kind: Added, New: line})
	}
	return out
}

// Similar reports whether two lines are close enough to be the same sentence written two ways.
//
// **The threshold lives here, with the score.** A caller that compared two lines with its own number
// would make "user edited this" mean something different in `check` and in the version diff.
func Similar(a, b string) bool { return similarity(a, b) >= 0.5 }

// similarity is a character-bigram Jaccard score over whitespace-free text.
//
// **Bigrams rather than edit distance.** The texts are Chinese with a few command names; a shared
// phrase moves many bigrams at once, so a rewritten sentence scores high without depending on a
// distance threshold that changes meaning between short and long lines.
func similarity(a, b string) float64 {
	left, right := bigrams(a), bigrams(b)
	if len(left) == 0 || len(right) == 0 {
		if strings.TrimSpace(a) == strings.TrimSpace(b) {
			return 1
		}
		return 0
	}
	shared := 0
	for gram := range left {
		if _, ok := right[gram]; ok {
			shared++
		}
	}
	union := len(left) + len(right) - shared
	if union == 0 {
		return 1
	}
	return float64(shared) / float64(union)
}

func bigrams(text string) map[string]struct{} {
	compact := []rune(strings.Join(strings.Fields(text), ""))
	out := make(map[string]struct{}, len(compact))
	for i := 0; i+1 < len(compact); i++ {
		out[string(compact[i:i+2])] = struct{}{}
	}
	return out
}

func nonEmptyLines(text string) []string {
	out := make([]string, 0)
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

// FormatChange is the one-line rendering an agent reads, shared by `self rule check` and the notice.
func FormatChange(change Change) string {
	if change.Kind == Modified {
		return fmt.Sprintf("修改：%s → %s", change.Old, change.New)
	}
	return "新增：" + change.New
}
