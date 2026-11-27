package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const reply = `{"data":{"viewer":{"login":"me","pullRequests":{"nodes":[
 {"number":5,"title":"Fix","url":"u","isDraft":false,"createdAt":"2026-11-01T00:00:00Z","updatedAt":"2026-11-02T00:00:00Z",
  "reviewDecision":"CHANGES_REQUESTED","mergeable":"MERGEABLE","comments":{"totalCount":0},
  "repository":{"nameWithOwner":"up/stream","owner":{"login":"up"}},
  "commits":{"nodes":[{"commit":{"statusCheckRollup":{"state":"SUCCESS"}}}]}},
 {"number":9,"title":"Mine","url":"u","isDraft":false,"createdAt":"2026-11-01T00:00:00Z","updatedAt":"2026-11-02T00:00:00Z",
  "reviewDecision":"","mergeable":"MERGEABLE","comments":{"totalCount":0},
  "repository":{"nameWithOwner":"me/own","owner":{"login":"me"}},
  "commits":{"nodes":[{"commit":{"statusCheckRollup":null}}]}}
]}}}}`

func invoke(t *testing.T, status int, tokenFn func() (string, error), args ...string) (int, string, string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(reply))
	}))
	defer srv.Close()
	var out, errb bytes.Buffer
	code := run(context.Background(), args, &out, &errb, srv.URL, tokenFn)
	return code, out.String(), errb.String()
}

func ok() (string, error) { return "tok", nil }

func TestDefaultHidesOwnRepositories(t *testing.T) {
	code, out, _ := invoke(t, 200, ok)
	if code != 0 || !strings.Contains(out, "up/stream#5") || strings.Contains(out, "me/own#9") {
		t.Errorf("code=%d out:\n%s", code, out)
	}
	if !strings.Contains(out, "needs you") || !strings.Contains(out, "-> changes requested") {
		t.Errorf("problem was not highlighted:\n%s", out)
	}
}

func TestAllIncludesOwnRepositories(t *testing.T) {
	_, out, _ := invoke(t, 200, ok, "-all")
	if !strings.Contains(out, "me/own#9") {
		t.Errorf("own PR missing:\n%s", out)
	}
}

func TestJSON(t *testing.T) {
	_, out, _ := invoke(t, 200, ok, "-json")
	if !strings.Contains(out, `"repo": "up/stream"`) || strings.Contains(out, "me/own") {
		t.Errorf("json:\n%s", out)
	}
}

func TestErrors(t *testing.T) {
	if code, _, errOut := invoke(t, 200, func() (string, error) { return "", errors.New("no token") }); code != 1 || !strings.Contains(errOut, "no token") {
		t.Errorf("token error: code=%d err=%q", code, errOut)
	}
	if code, _, errOut := invoke(t, 401, ok); code != 1 || !strings.Contains(errOut, "rejected the token") {
		t.Errorf("401: code=%d err=%q", code, errOut)
	}
	if code, _, _ := invoke(t, 200, ok, "-nope"); code != 2 {
		t.Errorf("bad flag: code=%d", code)
	}
}

func TestVersion(t *testing.T) {
	if _, out, _ := invoke(t, 200, ok, "-version"); strings.TrimSpace(out) != "dev" {
		t.Errorf("version = %q", out)
	}
}

func TestTokenFromEnvironment(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", " abc ")
	if got, err := token(); err != nil || got != "abc" {
		t.Errorf("token = %q, %v", got, err)
	}
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "fallback")
	if got, err := token(); err != nil || got != "fallback" {
		t.Errorf("fallback = %q, %v", got, err)
	}
}
