package radar

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)

type node struct {
	repo, owner string
	number      int
	title       string
	draft       bool
	review      string
	mergeable   string
	checks      string
	updated     time.Time
}

func body(login string, nodes ...node) string {
	var items []string
	for _, n := range nodes {
		rollup := "null"
		if n.checks != "" {
			rollup = fmt.Sprintf(`{"state":%q}`, n.checks)
		}
		items = append(items, fmt.Sprintf(`{
			"number": %d, "title": %q, "url": "https://example.test/%d", "isDraft": %t,
			"createdAt": %q, "updatedAt": %q, "reviewDecision": %q, "mergeable": %q,
			"comments": {"totalCount": 2},
			"repository": {"nameWithOwner": %q, "owner": {"login": %q}},
			"commits": {"nodes": [{"commit": {"statusCheckRollup": %s}}]}
		}`, n.number, n.title, n.number, n.draft, n.updated.Add(-72*time.Hour).Format(time.RFC3339), n.updated.Format(time.RFC3339),
			n.review, n.mergeable, n.repo, n.owner, rollup))
	}
	return fmt.Sprintf(`{"data":{"viewer":{"login":%q,"pullRequests":{"nodes":[%s]}}}}`, login, strings.Join(items, ","))
}

func serve(t *testing.T, status int, headers map[string]string, payload string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer tok" {
			t.Errorf("Authorization = %q", got)
		}
		for k, v := range headers {
			w.Header().Set(k, v)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(payload))
	}))
}

func fetch(t *testing.T, srv *httptest.Server) (string, []PR, error) {
	t.Helper()
	return (&Client{URL: srv.URL, Token: "tok"}).Fetch(context.Background())
}

func TestFetchMapsFields(t *testing.T) {
	srv := serve(t, 200, nil, body("me", node{"o/r", "o", 7, "Fix the thing", false, "APPROVED", "MERGEABLE", "SUCCESS", now}))
	defer srv.Close()
	login, prs, err := fetch(t, srv)
	if err != nil || login != "me" || len(prs) != 1 {
		t.Fatalf("login=%q prs=%+v err=%v", login, prs, err)
	}
	p := prs[0]
	if p.Repo != "o/r" || p.Number != 7 || p.Review != "approved" || p.Checks != "success" || p.Mergeable != "mergeable" || p.Comments != 2 || p.Own {
		t.Errorf("pr = %+v", p)
	}
	if p.Status != "ready" {
		t.Errorf("status = %q, want ready", p.Status)
	}
}

func TestOwnRepositoriesAreDetectedCaseInsensitively(t *testing.T) {
	srv := serve(t, 200, nil, body("Me", node{repo: "me/own", owner: "me", number: 1, updated: now}, node{repo: "x/up", owner: "x", number: 2, updated: now}))
	defer srv.Close()
	_, prs, err := fetch(t, srv)
	if err != nil {
		t.Fatal(err)
	}
	if !prs[0].Own || prs[1].Own {
		t.Errorf("own flags = %v %v", prs[0].Own, prs[1].Own)
	}
}

func TestMissingChecksAreReportedAsNone(t *testing.T) {
	srv := serve(t, 200, nil, body("me", node{repo: "x/up", owner: "x", number: 1, updated: now}))
	defer srv.Close()
	_, prs, _ := fetch(t, srv)
	if prs[0].Checks != "none" || prs[0].Status != "waiting" {
		t.Errorf("pr = %+v", prs[0])
	}
}

func TestClassify(t *testing.T) {
	tests := []struct {
		name     string
		pr       PR
		status   string
		problems int
	}{
		{"changes requested", PR{Review: "changes_requested", Checks: "success"}, "needs you", 1},
		{"failing checks", PR{Checks: "failure"}, "needs you", 1},
		{"errored checks", PR{Checks: "error"}, "needs you", 1},
		{"conflict", PR{Mergeable: "conflicting"}, "needs you", 1},
		{"everything wrong", PR{Review: "changes_requested", Checks: "failure", Mergeable: "conflicting"}, "needs you", 3},
		{"draft", PR{Draft: true, Checks: "pending"}, "draft", 0},
		{"draft with failure still needs you", PR{Draft: true, Checks: "failure"}, "needs you", 1},
		{"approved and green", PR{Review: "approved", Checks: "success"}, "ready", 0},
		{"approved but pending", PR{Review: "approved", Checks: "pending"}, "waiting", 0},
		{"review required", PR{Review: "review_required", Checks: "success"}, "waiting", 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			pr := tc.pr
			classify(&pr)
			if pr.Status != tc.status || len(pr.Problems) != tc.problems {
				t.Errorf("status=%q problems=%v, want %q and %d", pr.Status, pr.Problems, tc.status, tc.problems)
			}
		})
	}
}

func TestSelectFiltersAndOrders(t *testing.T) {
	prs := []PR{
		{Repo: "a/own", Own: true, Status: "waiting", Updated: now},
		{Repo: "b/old", Status: "waiting", Updated: now.Add(-48 * time.Hour)},
		{Repo: "c/new", Status: "waiting", Updated: now.Add(-time.Hour)},
		{Repo: "d/stuck", Status: "needs you", Updated: now.Add(-240 * time.Hour)},
	}
	got := Select(prs, false)
	var order []string
	for _, p := range got {
		order = append(order, p.Repo)
	}
	if strings.Join(order, " ") != "d/stuck c/new b/old" {
		t.Errorf("order = %v", order)
	}
	if all := Select(prs, true); len(all) != 4 || all[0].Repo != "d/stuck" {
		t.Errorf("all = %+v", all)
	}
}

func TestAge(t *testing.T) {
	for d, want := range map[time.Duration]string{
		10 * time.Second: "now", 5 * time.Minute: "5m", 3 * time.Hour: "3h", 47 * time.Hour: "47h", 49 * time.Hour: "2d", 240 * time.Hour: "10d",
	} {
		if got := Age(now, now.Add(-d)); got != want {
			t.Errorf("Age(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestWriteTable(t *testing.T) {
	prs := []PR{
		{Status: "needs you", Repo: "o/r", Number: 12, Updated: now.Add(-5 * time.Hour), Checks: "failure", Review: "changes_requested", Title: "Fix it", Problems: []string{"changes requested", "checks failing"}},
		{Status: "waiting", Repo: "o/long-name", Number: 3, Updated: now.Add(-72 * time.Hour), Checks: "none", Title: strings.Repeat("t", 80)},
	}
	var buf bytes.Buffer
	if err := WriteTable(&buf, prs, now); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"STATUS", "o/r#12", "5h", "changes requested", "-> changes requested, checks failing", "3d", "…"} {
		if !strings.Contains(out, want) {
			t.Errorf("table is missing %q:\n%s", want, out)
		}
	}
	buf.Reset()
	if err := WriteTable(&buf, nil, now); err != nil || !strings.Contains(buf.String(), "no open pull requests") {
		t.Errorf("empty table = %q, %v", buf.String(), err)
	}
}

func TestWriteJSON(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteJSON(&buf, nil); err != nil || strings.TrimSpace(buf.String()) != "[]" {
		t.Fatalf("empty JSON = %q, %v", buf.String(), err)
	}
	buf.Reset()
	if err := WriteJSON(&buf, []PR{{Repo: "o/r", Number: 1}}); err != nil {
		t.Fatal(err)
	}
	var back []PR
	if err := json.Unmarshal(buf.Bytes(), &back); err != nil || len(back) != 1 || back[0].Repo != "o/r" {
		t.Errorf("round trip: %v %+v", err, back)
	}
}

func TestFetchErrors(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		headers map[string]string
		payload string
		want    string
	}{
		{"unauthorized", 401, nil, `{"message":"Bad credentials"}`, "rejected the token"},
		{"rate limited", 403, map[string]string{"Retry-After": "42"}, `{}`, "retry after 42s"},
		{"too many requests", 429, nil, `{}`, "rate limited"},
		{"plain forbidden", 403, nil, `{"message":"Resource not accessible"}`, "http 403"},
		{"server error", 502, nil, "bad gateway", "http 502"},
		{"graphql errors", 200, nil, `{"errors":[{"message":"Field x missing"},{"message":"second"}]}`, "Field x missing; second"},
		{"invalid json", 200, nil, `<html>`, "decode response"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := serve(t, tc.status, tc.headers, tc.payload)
			defer srv.Close()
			_, _, err := fetch(t, srv)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestFetchNetworkError(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	if _, _, err := (&Client{URL: url, Token: "tok"}).Fetch(context.Background()); err == nil {
		t.Fatal("want an error for an unreachable server")
	}
}
