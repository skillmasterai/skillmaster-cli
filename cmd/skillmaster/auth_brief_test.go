package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/skillmasterai/skillmaster-cli/internal/credentials"
)

// The install flow asks one question — is this machine logged in? — and the brief answer must
// stay down to that one line. Account, device, scopes and expiry are the person's facts, not the
// install's, and `auth status` (without the flag) still shows them when the person asks.
func TestAuthStatusBriefPrintsOnlyTheLoginState(t *testing.T) {
	server, _ := serveMe(t, http.StatusOK, keyBody("k", "skills:read", ""))
	t.Cleanup(server.Close)

	t.Run("logged in", func(t *testing.T) {
		store := credentials.EnvStore{Fallback: &stubStore{
			found: true,
			creds: credentials.Credentials{AccessToken: "skm_live_abcdef123456"},
		}}
		var err error
		out := captureStdout(t, func() {
			err = authStatusBrief(context.Background(), server.URL, store)
		})
		if err != nil {
			t.Fatalf("authStatusBrief: %v", err)
		}
		if got := strings.TrimSpace(out); got != "已登录" {
			t.Fatalf("brief output = %q, want only 已登录", got)
		}
	})

	t.Run("no credential", func(t *testing.T) {
		store := credentials.EnvStore{Fallback: &stubStore{found: false}}
		var err error
		out := captureStdout(t, func() {
			err = authStatusBrief(context.Background(), server.URL, store)
		})
		if err == nil {
			t.Fatal("authStatusBrief returned nil; the install flow must see exit 1 for no credential")
		}
		if got := strings.TrimSpace(out); got != "未登录" {
			t.Fatalf("brief output = %q, want only 未登录", got)
		}
	})

	t.Run("credential refused", func(t *testing.T) {
		refused := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":"token_expired","message":"This credential has expired."}}`))
		}))
		t.Cleanup(refused.Close)
		store := credentials.EnvStore{Fallback: &stubStore{
			found: true,
			creds: credentials.Credentials{AccessToken: "skm_live_abcdef123456"},
		}}
		var err error
		out := captureStdout(t, func() {
			err = authStatusBrief(context.Background(), refused.URL, store)
		})
		if err == nil {
			t.Fatal("authStatusBrief returned nil; a refused credential must keep exit 4")
		}
		if got := strings.TrimSpace(out); got != "未登录" {
			t.Fatalf("brief output = %q, want only 未登录", got)
		}
		if code := refusalCode(err); code != "token_expired" {
			t.Fatalf("refusal code = %q, want token_expired", code)
		}
	})
}
