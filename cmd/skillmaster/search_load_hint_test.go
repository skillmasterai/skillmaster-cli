package main

import (
	"net/http"
	"strings"
	"testing"
)

// **An address is not an action.** The search result has to name the command that loads it; without
// this line an agent reached for its host's Skill tool and got "unknown skill" (v103).
func TestSearchPrintsTheLoadHint(t *testing.T) {
	newFakeServer(t, func(recordedRequest) (int, string) {
		return http.StatusOK, `{"skills":[
			{"name":"meeting-notes","namespace":"ann","description":"整理会议纪要。"}
		],"next_cursor":null,"note":null}`
	})

	out := mustRun(t, "skills", "search", "整理会议纪要")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if lines[len(lines)-1] != loadHint {
		t.Errorf("last line = %q, want %q", lines[len(lines)-1], loadHint)
	}
	if !strings.Contains(loadHint, "skmr skill invoke") {
		t.Errorf("the load hint does not name the command: %q", loadHint)
	}
}

// **Nothing found, nothing to load.** The hint would name a row that is not on screen.
func TestSearchWithoutResultsHasNoLoadHint(t *testing.T) {
	newFakeServer(t, func(recordedRequest) (int, string) {
		return http.StatusOK, `{"skills":[],"next_cursor":null,"note":null}`
	})

	if out := mustRun(t, "skills", "search", "不存在的词"); strings.Contains(out, "加载某一个") {
		t.Errorf("an empty answer carried the load hint:\n%s", out)
	}
}

// **Public candidates are results too.** The empty library path prints them below the count line;
// the load hint still has to follow them.
func TestSearchPublicOnlyPrintsTheLoadHint(t *testing.T) {
	newFakeServer(t, func(recordedRequest) (int, string) {
		return http.StatusOK, `{"skills":[],"next_cursor":null,"note":null,
			"public_matches":1,
			"public_candidates":[{"name":"qr","namespace":"pub","description":"生成二维码。"}]}`
	})

	out := mustRun(t, "skills", "search", "生成二维码")
	if !strings.Contains(out, "pub/qr") {
		t.Fatalf("the public candidate was not printed:\n%s", out)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if lines[len(lines)-1] != loadHint {
		t.Errorf("last line = %q, want %q", lines[len(lines)-1], loadHint)
	}
}
