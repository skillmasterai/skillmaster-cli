package prompt

import (
	"strings"
	"testing"
)

// **The history ends at exactly the text this binary prints.** A snapshot that silently disagrees
// with `block.md` would tell an agent to write one text while `self rule print` returns another.
func TestVersionsEndAtTheCurrentBlock(t *testing.T) {
	versions := Versions()
	if len(versions) < 4 {
		t.Fatalf("only %d versions are embedded", len(versions))
	}
	last := versions[len(versions)-1]
	if last.Number != LatestVersion {
		t.Errorf("last version = %d, want %d", last.Number, LatestVersion)
	}
	if last.Text != string(Block()) {
		t.Error("the last snapshot is not the current block")
	}
	for number := 2; number <= LatestVersion; number++ {
		if _, ok := Text(number); !ok {
			t.Errorf("version %d is missing", number)
		}
	}
	if _, ok := Text(1); ok {
		t.Error("version 1 was inferred; only snapshots are allowed")
	}
}

// **v103's only change is the search line.** The notice quotes exactly this; a diff that returned the
// whole block would make the agent re-read what it already has.
func TestLineDiffFindsTheSearchLineChange(t *testing.T) {
	old, _ := Text(4)
	changes := LineDiff(4, LatestVersion)
	if len(changes) != 1 {
		t.Fatalf("changes = %+v, want one", changes)
	}
	change := changes[0]
	if change.Kind != Modified {
		t.Fatalf("kind = %v, want Modified", change.Kind)
	}
	if !strings.Contains(old, change.Old) {
		t.Errorf("the old line %q is not in v4", change.Old)
	}
	if !strings.Contains(change.New, "skmr skill invoke") {
		t.Errorf("the new line does not name the loader: %q", change.New)
	}
}

// **The login line is added in v3 and rewritten in v4.** The second is a modification, not a second
// addition; an agent that only appended would leave the retired command in the file.
func TestLineDiffPairsTheLoginRewrite(t *testing.T) {
	changes := LineDiff(2, 4)
	sawAdded, sawModified := false, false
	for _, change := range changes {
		if change.Kind == Added && strings.Contains(change.New, "`skmr login`") {
			sawAdded = true
		}
		if change.Kind == Modified && strings.Contains(change.Old, "`skmr login`") &&
			strings.Contains(change.New, "`skmr auth login`") {
			sawModified = true
		}
	}
	if !sawAdded || !sawModified {
		t.Errorf("changes = %+v, want the login added and then rewritten", changes)
	}
}

// **A deletion is not an instruction.** Removing a line is the product's change; the user's file is
// not rewritten for it, so the diff must not return it at all.
func TestLineDiffDoesNotReportDeletions(t *testing.T) {
	if changes := diffLines([]string{"甲", "乙", "丙"}, []string{"甲", "丙"}); len(changes) != 0 {
		t.Errorf("changes = %+v, want none", changes)
	}
}

// **The threshold separates a rewrite from an unrelated sentence.** v4's search line and v5's are the
// same sentence with one clause; a different rule line is not a match.
func TestSimilarPairsTheRewriteAndRejectsAnotherLine(t *testing.T) {
	v4, _ := Text(4)
	v5, _ := Text(LatestVersion)
	oldSearch := lineContaining(t, v4, "开始任何任务前")
	newSearch := lineContaining(t, v5, "开始任何任务前")
	login := lineContaining(t, v5, "凭据失效")
	if !Similar(oldSearch, newSearch) {
		t.Error("the v4/v5 search lines were not paired")
	}
	if Similar(newSearch, login) {
		t.Error("the search line was paired with the login line")
	}
}

// **v2's signature is its whole text.** v1 was a one-line rule; there is no paragraph to diff
// against, so the first paragraph is all new.
func TestSignatureOfTheFirstParagraphIsEveryLine(t *testing.T) {
	v2, _ := Text(2)
	if got, want := len(Signature(2)), len(nonEmptyLines(v2)); got != want {
		t.Errorf("Signature(2) = %d lines, want %d", got, want)
	}
}

func lineContaining(t *testing.T, text, fragment string) string {
	t.Helper()
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, fragment) {
			return strings.TrimSpace(line)
		}
	}
	t.Fatalf("%q is not in the block", fragment)
	return ""
}
