package rule

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLocalStateRoundTrips(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC).Format(time.RFC3339)
	want := LocalState{
		Schema:          StateSchema,
		ReportedAt:      now,
		AppliedVersion:  Version,
		DeclinedVersion: Version - 1,
		NotifiedVersion: Version,
		NotifiedAt:      now,
	}
	if err := SaveLocalState(dir, want); err != nil {
		t.Fatal(err)
	}
	got, known, err := LoadLocalState(dir)
	if err != nil || !known {
		t.Fatalf("LoadLocalState: %+v, known = %v, err = %v", got, known, err)
	}
	if got != want {
		t.Errorf("state = %+v, want %+v", got, want)
	}
	info, err := os.Stat(LocalStatePath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
}

// **The save must not replace the file.** A sandbox that allows writes but not deletes refuses a
// rename over an existing name; the state would never persist and the notice or report would
// repeat on every command.
func TestSaveLocalStateOverwritesInPlace(t *testing.T) {
	dir := t.TempDir()
	if err := SaveLocalState(dir, LocalState{AppliedVersion: 1}); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(LocalStatePath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveLocalState(dir, LocalState{AppliedVersion: 2}); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(LocalStatePath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) {
		t.Error("the save replaced the file; a sandbox that allows writes but not deletes would refuse")
	}
	st, _, err := LoadLocalState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.AppliedVersion != 2 {
		t.Errorf("applied_version = %d, want 2", st.AppliedVersion)
	}
}

// **An older file that was writable by others is narrowed, not left wide.** Writing in place keeps
// the existing mode, so the save has to set 0600 itself; a sandbox that refuses chmod must not turn
// a successful save into an error, which is why the failure is ignored.
func TestSaveLocalStateNarrowsAnExistingFile(t *testing.T) {
	dir := t.TempDir()
	path := LocalStatePath(dir)
	if err := os.WriteFile(path, []byte(`{"schema":3}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SaveLocalState(dir, LocalState{NotifiedVersion: 1}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600 after the save", info.Mode().Perm())
	}
}

// **A torn in-place write is recovered, not fatal.** The next save repairs it; the cost is one
// extra notice or report, never permanent silence.
func TestLoadLocalStateTreatsACorruptFileAsFresh(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(LocalStatePath(dir), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, known, err := LoadLocalState(dir)
	if err != nil || known || st.Schema != StateSchema {
		t.Fatalf("state = %+v, known = %v, err = %v; want a fresh state", st, known, err)
	}
	if err := SaveLocalState(dir, LocalState{NotifiedVersion: Version}); err != nil {
		t.Fatal(err)
	}
	st, known, err = LoadLocalState(dir)
	if err != nil || !known || st.NotifiedVersion != Version {
		t.Errorf("state = %+v, known = %v, err = %v; want the repaired state", st, known, err)
	}
}

// **The file holds versions and timestamps, never a path.** A path or a file name appearing here
// would be the ledger again, which is the thing 1.10.1 removed (ADR 0249 §决定 3).
func TestLocalStateHoldsOnlyTheThrottles(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC).Format(time.RFC3339)
	if err := SaveLocalState(dir, LocalState{
		ReportedAt: now, AppliedVersion: 5, DeclinedVersion: 4, NotifiedVersion: 5, NotifiedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	blob, err := os.ReadFile(LocalStatePath(dir))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(blob, &fields); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{
		"schema": true, "reported_at": true, "applied_version": true, "declined_version": true,
		"notified_version": true, "notified_at": true,
	}
	for key := range fields {
		if !want[key] {
			t.Errorf("the state file carries %q", key)
		}
	}
	for key := range want {
		if _, ok := fields[key]; !ok {
			t.Errorf("the state file is missing %q", key)
		}
	}
}

// **An upgrade does not repeat what 1.x already did.** The first run reads the two old files once
// and leaves them where they are; the old `hinted_version` is a notice, not an application.
func TestLoadLocalStateSeedsFromTheLegacyFiles(t *testing.T) {
	dir := t.TempDir()
	report := []byte(`{"sent_at":"2026-11-20T08:00:00Z"}`)
	if err := os.WriteFile(filepath.Join(dir, "rule-report.json"), report, 0o644); err != nil {
		t.Fatal(err)
	}
	hint := []byte(`{"hinted_version":2}`)
	if err := os.WriteFile(filepath.Join(dir, "rule-hint.json"), hint, 0o644); err != nil {
		t.Fatal(err)
	}
	st, known, err := LoadLocalState(dir)
	if err != nil || known {
		t.Fatalf("known = %v, err = %v; want a fresh state", known, err)
	}
	if st.ReportedAt != "2026-11-20T08:00:00Z" || st.NotifiedVersion != 2 || st.AppliedVersion != 0 {
		t.Errorf("state = %+v, want the old report and notice seeded, nothing applied", st)
	}
	for _, name := range []string{"rule-report.json", "rule-hint.json"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("%s was removed: %v", name, err)
		}
	}
}

// A corrupt old file seeds nothing; it must not stop the new state from working either.
func TestLoadLocalStateIgnoresCorruptLegacyFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "rule-report.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rule-hint.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, known, err := LoadLocalState(dir)
	if err != nil || known {
		t.Fatalf("known = %v, err = %v", known, err)
	}
	if st.ReportedAt != "" || st.NotifiedVersion != 0 {
		t.Errorf("state = %+v, want an empty seed", st)
	}
}

// **schema 2's `hinted_version` becomes `notified_version`, never `applied_version`.** That equality
// was the bug: an announcement was recorded as completion.
func TestSchema2DeclineMigratesPerVersion(t *testing.T) {
	dir := t.TempDir()
	raw := `{"schema":2,"hinted_version":4,"declined":true,"reported_at":"2026-12-01T00:00:00Z"}`
	if err := os.WriteFile(LocalStatePath(dir), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	st, known, err := LoadLocalState(dir)
	if err != nil || !known {
		t.Fatalf("known = %v, err = %v", known, err)
	}
	if st.Schema != StateSchema {
		t.Errorf("schema = %d, want %d", st.Schema, StateSchema)
	}
	if st.AppliedVersion != 0 {
		t.Errorf("applied_version = %d, want 0", st.AppliedVersion)
	}
	if st.DeclinedVersion != schema2RuleVersion {
		t.Errorf("declined_version = %d, want %d", st.DeclinedVersion, schema2RuleVersion)
	}
	if st.NotifiedVersion != 4 || st.NotifiedAt != "" {
		t.Errorf("notified = %d at %q, want 4 with no time", st.NotifiedVersion, st.NotifiedAt)
	}
	if err := SaveLocalState(dir, st); err != nil {
		t.Fatal(err)
	}
	blob, err := os.ReadFile(LocalStatePath(dir))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(blob, &fields); err != nil {
		t.Fatal(err)
	}
	if _, ok := fields["declined"]; ok {
		t.Error("a schema 3 save still writes the schema 2 `declined`")
	}
	if _, ok := fields["hinted_version"]; ok {
		t.Error("a schema 3 save still writes the schema 2 `hinted_version`")
	}
}

// **An unparseable timestamp is due.** A broken state file must not silence reporting for ever.
func TestReportDue(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		st   LocalState
		want bool
	}{
		{"never reported", LocalState{}, true},
		{"an hour ago", LocalState{ReportedAt: now.Add(-time.Hour).Format(time.RFC3339)}, false},
		{"23 hours ago", LocalState{ReportedAt: now.Add(-23 * time.Hour).Format(time.RFC3339)}, false},
		{"exactly a day ago", LocalState{ReportedAt: now.Add(-ReportInterval).Format(time.RFC3339)}, true},
		{"unparseable", LocalState{ReportedAt: "yesterday"}, true},
	}
	for _, tc := range cases {
		if got := ReportDue(tc.st, now); got != tc.want {
			t.Errorf("%s: due = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// **HintDue has two stops, not one.** Applied and declined are separate answers; a notice printed
// an hour ago is only a throttle, and the same version comes back after a day.
func TestHintDue(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		st   LocalState
		want bool
	}{
		{"fresh", LocalState{}, true},
		{"applied", LocalState{AppliedVersion: Version}, false},
		{"declined", LocalState{DeclinedVersion: Version}, false},
		{"applied an older version", LocalState{AppliedVersion: Version - 1}, true},
		{"notified an hour ago", LocalState{NotifiedVersion: Version, NotifiedAt: now.Add(-time.Hour).Format(time.RFC3339)}, false},
		{"notified 25 hours ago", LocalState{NotifiedVersion: Version, NotifiedAt: now.Add(-25 * time.Hour).Format(time.RFC3339)}, true},
		{"notified an older version", LocalState{NotifiedVersion: Version - 1, NotifiedAt: now.Format(time.RFC3339)}, true},
		{"unparseable notice time", LocalState{NotifiedVersion: Version, NotifiedAt: "yesterday"}, true},
	}
	for _, tc := range cases {
		if got := HintDue(tc.st, Version, now); got != tc.want {
			t.Errorf("%s: due = %v, want %v", tc.name, got, tc.want)
		}
	}
	// **A decline stops one version, not the next one.** This is the whole difference from the
	// old permanent `declined` flag.
	if !HintDue(LocalState{DeclinedVersion: Version}, Version+1, now) {
		t.Error("a decline of the current version blocked the next version")
	}
}

// **MarkReported keeps the other fields.** A report must not clear an application or a refusal.
func TestMarkReportedKeepsTheOtherFields(t *testing.T) {
	dir := t.TempDir()
	if err := SaveLocalState(dir, LocalState{
		AppliedVersion: Version, DeclinedVersion: Version - 1, NotifiedVersion: Version,
	}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	MarkReported(dir, now)
	st, _, err := LoadLocalState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.ReportedAt != now.Format(time.RFC3339) || st.AppliedVersion != Version ||
		st.DeclinedVersion != Version-1 || st.NotifiedVersion != Version {
		t.Errorf("state = %+v, want only reported_at changed", st)
	}
}

func TestSetDeclinedWritesOnlyThatField(t *testing.T) {
	dir := t.TempDir()
	if err := SaveLocalState(dir, LocalState{AppliedVersion: Version}); err != nil {
		t.Fatal(err)
	}
	if err := SetDeclined(dir, Version); err != nil {
		t.Fatal(err)
	}
	st, _, err := LoadLocalState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.DeclinedVersion != Version || st.AppliedVersion != Version {
		t.Errorf("state = %+v, want declined set and applied kept", st)
	}
}

func TestClearDeclinedClearsTheThrottle(t *testing.T) {
	dir := t.TempDir()
	if err := SaveLocalState(dir, LocalState{
		AppliedVersion: Version, DeclinedVersion: Version,
		NotifiedVersion: Version, NotifiedAt: "2026-12-13T12:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}
	if err := ClearDeclined(dir); err != nil {
		t.Fatal(err)
	}
	st, _, err := LoadLocalState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.DeclinedVersion != 0 || st.NotifiedVersion != 0 || st.NotifiedAt != "" || st.AppliedVersion != Version {
		t.Errorf("state = %+v, want the decline and throttle cleared, applied kept", st)
	}
}

func TestMarkAppliedWritesOnlyThatField(t *testing.T) {
	dir := t.TempDir()
	if err := MarkApplied(dir, Version); err != nil {
		t.Fatal(err)
	}
	st, _, err := LoadLocalState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.AppliedVersion != Version || st.DeclinedVersion != 0 {
		t.Errorf("state = %+v, want applied set only", st)
	}
}

// No state file at all is not an error: it is the first run on a machine.
func TestLoadLocalStateOnAFreshMachine(t *testing.T) {
	st, known, err := LoadLocalState(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if known || st.Schema != StateSchema || st.AppliedVersion != 0 || st.DeclinedVersion != 0 {
		t.Errorf("state = %+v, known = %v, want a fresh schema-3 state", st, known)
	}
}

// **Every version this binary carries has a note.** The update notice quotes it; a version with no
// note would fall back to "update the rule" with no diff, the shape of an injection.
func TestTheCurrentRuleVersionHasANote(t *testing.T) {
	if VersionNote(Version) == "" {
		t.Errorf("rule.Version %d has no entry in VersionNotes", Version)
	}
	if VersionNote(-1) != "" {
		t.Error("an unknown version produced a note")
	}
}
