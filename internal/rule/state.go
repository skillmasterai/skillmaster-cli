package rule

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// StateFile is the one local file this package keeps: versions and timestamps, no paths, no text
// (ADR 0249, ADR 0262).
//
// **It is not a ledger.** It answers four questions — when the last coverage report went out, which
// rule version the machine has applied, which one the person declined, and when that version was
// last announced. None of them names a file.
const StateFile = "rule-state.json"

// StateSchema is the shape this build writes. **A schema 2 file is read, not rewritten**, until the
// next save (ADR 0262).
const StateSchema = 3

// schema2RuleVersion is the rule version every schema 2 file was written against.
//
// 1.10.1–1.10.4 carried rule version 4 and the four-key state. A `declined: true` in that file meant
// "stop asking about the rule as it is now"; the next rule version asks once more, which is the
// per-version decline ADR 0262 decided.
const schema2RuleVersion = 4

// ReportInterval is how often a machine reports coverage.
const ReportInterval = 24 * time.Hour

// HintInterval is how often one rule version may be announced without being applied.
//
// **A day is the fix, not the old one-shot.** The hint used to be spent the moment it printed; a
// machine that missed it never heard about that version again. A day is long enough not to nag and
// short enough that a missed line comes back tomorrow.
const HintInterval = 24 * time.Hour

// LocalState is `rule-state.json`.
type LocalState struct {
	Schema          int    `json:"schema"`
	ReportedAt      string `json:"reported_at,omitempty"`
	AppliedVersion  int    `json:"applied_version,omitempty"`
	DeclinedVersion int    `json:"declined_version,omitempty"`
	NotifiedVersion int    `json:"notified_version,omitempty"`
	NotifiedAt      string `json:"notified_at,omitempty"`

	// The schema 2 fields. **Read for migration, written as zero** — `omitempty` keeps them out of
	// a schema 3 file, and LoadLocalState folds them into the fields above.
	HintedVersion int  `json:"hinted_version,omitempty"`
	Declined      bool `json:"declined,omitempty"`
}

// LocalStatePath is where the state file lives under this run's config directory.
func LocalStatePath(dir string) string { return filepath.Join(dir, StateFile) }

// LoadLocalState reads the file, seeding it from the two files v96 left behind when it is absent.
//
// **A missing file is a fresh machine, not an error.** The seed exists so an upgrade does not repeat
// a report the 1.x binary already sent; the old files are left where they are (nothing reads them
// again).
func LoadLocalState(dir string) (LocalState, bool, error) {
	blob, err := os.ReadFile(LocalStatePath(dir))
	if err == nil {
		var st LocalState
		if err := json.Unmarshal(blob, &st); err != nil {
			// **A torn write is no state, not a dead end.** Saving in place can leave a partial
			// file; treating it as fresh lets the next save repair it. The cost is one extra
			// notice or report, never permanent silence.
			return LocalState{Schema: StateSchema}, false, nil
		}
		return migrate(st), true, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return LocalState{}, false, err
	}
	// **Schema zero so migrate folds the old fields.** A seeded `hinted_version` is a notice, not an
	// application; starting at schema 3 would skip the fold and leave the old field set.
	st := LocalState{}
	if blob, err := os.ReadFile(filepath.Join(dir, "rule-report.json")); err == nil {
		var old struct {
			SentAt string `json:"sent_at"`
		}
		if json.Unmarshal(blob, &old) == nil {
			st.ReportedAt = old.SentAt
		}
	}
	if blob, err := os.ReadFile(filepath.Join(dir, "rule-hint.json")); err == nil {
		var old struct {
			HintedVersion int `json:"hinted_version"`
		}
		if json.Unmarshal(blob, &old) == nil {
			st.HintedVersion = old.HintedVersion
		}
	}
	return migrate(st), false, nil
}

// migrate folds a schema 2 file into schema 3.
//
// **`hinted_version` is not `applied_version`.** That equality was the bug: the old build recorded
// "announced" as "done". The old value becomes `notified_version` only, so the file still has to be
// updated (or the version declined) before the hint stops.
func migrate(st LocalState) LocalState {
	if st.Schema >= StateSchema {
		return st
	}
	if st.HintedVersion != 0 && st.NotifiedVersion == 0 {
		st.NotifiedVersion = st.HintedVersion
	}
	if st.Declined && st.DeclinedVersion == 0 {
		st.DeclinedVersion = schema2RuleVersion
	}
	st.HintedVersion = 0
	st.Declined = false
	st.Schema = StateSchema
	return st
}

// SaveLocalState writes the file in place; failure is the caller's to ignore, because a lost
// throttle only means the next command tries again.
//
// **In place, not temp-and-rename.** Replacing an existing name asks the filesystem to delete it,
// and a sandboxed agent (WorkBuddy 5.8.6, measured 2026-11-11 for the binary) allows writes to the
// state directory but not that delete. The save would fail silently and every command would repeat
// the notice or the report. A torn write is a corrupt file, which LoadLocalState treats as "no
// state", so the next save repairs it.
func SaveLocalState(dir string, st LocalState) error {
	st.Schema = StateSchema
	st.HintedVersion = 0
	st.Declined = false
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	blob, err := json.Marshal(st)
	if err != nil {
		return err
	}
	path := LocalStatePath(dir)
	if err := os.WriteFile(path, append(blob, '\n'), 0o600); err != nil {
		return err
	}
	// **Chmod is best effort.** A new file already has 0600; an older one may be wider. A sandbox
	// that refuses chmod must not turn a successful save into an error.
	if info, err := os.Stat(path); err == nil && info.Mode().Perm() != 0o600 {
		_ = os.Chmod(path, 0o600)
	}
	return nil
}

// ReportDue says whether the throttle has elapsed. An unreadable or unparseable timestamp counts as
// due: a broken state file must not silence reporting for ever.
func ReportDue(st LocalState, now time.Time) bool {
	if st.ReportedAt == "" {
		return true
	}
	last, err := time.Parse(time.RFC3339, st.ReportedAt)
	if err != nil {
		return true
	}
	return now.Sub(last) >= ReportInterval
}

// MarkReported records the attempt. **Before the request, not after** (v94): a dead endpoint must
// not turn "once a day" into "once per command".
func MarkReported(dir string, now time.Time) {
	st, _, err := LoadLocalState(dir)
	if err != nil {
		st = LocalState{Schema: StateSchema}
	}
	st.ReportedAt = now.UTC().Format(time.RFC3339)
	_ = SaveLocalState(dir, st)
}

// HintDue answers whether this command may announce the rule version.
//
// **Two stops, and neither is "it was printed once".** `applied_version` is the agent's report that
// the file is done; `declined_version` is the person's answer for this version. Until one of them
// reaches the running rule version, the hint comes back after HintInterval.
func HintDue(st LocalState, current int, now time.Time) bool {
	if current <= 0 {
		return false
	}
	if st.AppliedVersion >= current || st.DeclinedVersion >= current {
		return false
	}
	if st.NotifiedVersion != current || st.NotifiedAt == "" {
		return true
	}
	last, err := time.Parse(time.RFC3339, st.NotifiedAt)
	if err != nil {
		return true
	}
	return now.Sub(last) >= HintInterval
}

// MarkNotified records that this version was announced just now. **It is not `applied`**: the hint
// will return after HintInterval until the agent reports the file or the person declines.
func MarkNotified(dir string, version int, now time.Time) {
	st, _, err := LoadLocalState(dir)
	if err != nil {
		return
	}
	st.NotifiedVersion = version
	st.NotifiedAt = now.UTC().Format(time.RFC3339)
	_ = SaveLocalState(dir, st)
}

// MarkApplied records the agent's report that the machine's file is at this rule version.
func MarkApplied(dir string, version int) error {
	st, _, err := LoadLocalState(dir)
	if err != nil {
		return err
	}
	st.AppliedVersion = version
	return SaveLocalState(dir, st)
}

// SetDeclined records the person's answer for one rule version and nothing else.
func SetDeclined(dir string, version int) error {
	st, _, err := LoadLocalState(dir)
	if err != nil {
		return err
	}
	st.DeclinedVersion = version
	return SaveLocalState(dir, st)
}

// ClearDeclined undoes a decline and the notice's throttle, so the next command asks again.
func ClearDeclined(dir string) error {
	st, _, err := LoadLocalState(dir)
	if err != nil {
		return err
	}
	st.DeclinedVersion = 0
	st.NotifiedVersion = 0
	st.NotifiedAt = ""
	return SaveLocalState(dir, st)
}
