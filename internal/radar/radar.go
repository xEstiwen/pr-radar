package radar

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

const DefaultURL = "https://api.github.com/graphql"

const query = `query {
  viewer {
    login
    pullRequests(first: 100, states: OPEN, orderBy: {field: UPDATED_AT, direction: DESC}) {
      nodes {
        number title url isDraft createdAt updatedAt reviewDecision mergeable
        comments { totalCount }
        repository { nameWithOwner owner { login } }
        commits(last: 1) { nodes { commit { statusCheckRollup { state } } } }
      }
    }
  }
}`

type PR struct {
	Repo      string    `json:"repo"`
	Number    int       `json:"number"`
	Title     string    `json:"title"`
	URL       string    `json:"url"`
	Draft     bool      `json:"draft"`
	Created   time.Time `json:"created"`
	Updated   time.Time `json:"updated"`
	Review    string    `json:"review"`
	Mergeable string    `json:"mergeable"`
	Checks    string    `json:"checks"`
	Comments  int       `json:"comments"`
	Own       bool      `json:"own"`
	Status    string    `json:"status"`
	Problems  []string  `json:"problems"`
}

type Client struct {
	URL   string
	Token string
	HTTP  *http.Client
}

type response struct {
	Data struct {
		Viewer struct {
			Login        string `json:"login"`
			PullRequests struct {
				Nodes []struct {
					Number         int       `json:"number"`
					Title          string    `json:"title"`
					URL            string    `json:"url"`
					IsDraft        bool      `json:"isDraft"`
					CreatedAt      time.Time `json:"createdAt"`
					UpdatedAt      time.Time `json:"updatedAt"`
					ReviewDecision string    `json:"reviewDecision"`
					Mergeable      string    `json:"mergeable"`
					Comments       struct {
						TotalCount int `json:"totalCount"`
					} `json:"comments"`
					Repository struct {
						NameWithOwner string `json:"nameWithOwner"`
						Owner         struct {
							Login string `json:"login"`
						} `json:"owner"`
					} `json:"repository"`
					Commits struct {
						Nodes []struct {
							Commit struct {
								StatusCheckRollup *struct {
									State string `json:"state"`
								} `json:"statusCheckRollup"`
							} `json:"commit"`
						} `json:"nodes"`
					} `json:"commits"`
				} `json:"nodes"`
			} `json:"pullRequests"`
		} `json:"viewer"`
	} `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

// Fetch returns the open pull requests of the authenticated user.
func (c *Client) Fetch(ctx context.Context) (login string, prs []PR, err error) {
	payload, _ := json.Marshal(map[string]string{"query": query})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(payload))
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "pr-radar")

	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return "", nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", nil, err
	}

	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return "", nil, errors.New("GitHub rejected the token (401), run `gh auth login` or check GITHUB_TOKEN")
	case resp.StatusCode == http.StatusTooManyRequests, resp.StatusCode == http.StatusForbidden && limited(resp, body):
		return "", nil, fmt.Errorf("rate limited by GitHub, retry after %s", retryAfter(resp))
	case resp.StatusCode != http.StatusOK:
		return "", nil, fmt.Errorf("GitHub answered http %d: %s", resp.StatusCode, snippet(body))
	}

	var r response
	if err := json.Unmarshal(body, &r); err != nil {
		return "", nil, fmt.Errorf("decode response: %w", err)
	}
	if len(r.Errors) > 0 {
		msgs := make([]string, len(r.Errors))
		for i, e := range r.Errors {
			msgs[i] = e.Message
		}
		return "", nil, errors.New(strings.Join(msgs, "; "))
	}

	login = r.Data.Viewer.Login
	for _, n := range r.Data.Viewer.PullRequests.Nodes {
		pr := PR{
			Repo:      n.Repository.NameWithOwner,
			Number:    n.Number,
			Title:     n.Title,
			URL:       n.URL,
			Draft:     n.IsDraft,
			Created:   n.CreatedAt,
			Updated:   n.UpdatedAt,
			Review:    strings.ToLower(n.ReviewDecision),
			Mergeable: strings.ToLower(n.Mergeable),
			Comments:  n.Comments.TotalCount,
			Own:       strings.EqualFold(n.Repository.Owner.Login, login),
			Checks:    "none",
		}
		if len(n.Commits.Nodes) > 0 && n.Commits.Nodes[0].Commit.StatusCheckRollup != nil {
			pr.Checks = strings.ToLower(n.Commits.Nodes[0].Commit.StatusCheckRollup.State)
		}
		classify(&pr)
		prs = append(prs, pr)
	}
	return login, prs, nil
}

func limited(resp *http.Response, body []byte) bool {
	return resp.Header.Get("Retry-After") != "" || resp.Header.Get("X-RateLimit-Remaining") == "0" ||
		strings.Contains(strings.ToLower(string(body)), "rate limit")
}

func retryAfter(resp *http.Response) string {
	if v := resp.Header.Get("Retry-After"); v != "" {
		return v + "s"
	}
	return "a few minutes"
}

func snippet(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 200 {
		s = s[:200] + "..."
	}
	return s
}

// classify derives the status and the list of problems for a pull request.
func classify(pr *PR) {
	if pr.Review == "changes_requested" {
		pr.Problems = append(pr.Problems, "changes requested")
	}
	if pr.Checks == "failure" || pr.Checks == "error" {
		pr.Problems = append(pr.Problems, "checks failing")
	}
	if pr.Mergeable == "conflicting" {
		pr.Problems = append(pr.Problems, "merge conflict")
	}
	switch {
	case len(pr.Problems) > 0:
		pr.Status = "needs you"
	case pr.Draft:
		pr.Status = "draft"
	case pr.Review == "approved" && pr.Checks == "success":
		pr.Status = "ready"
	default:
		pr.Status = "waiting"
	}
}

// Select drops pull requests in the user's own repositories unless all is
// set, and puts those that need attention first, then the most recent.
func Select(prs []PR, all bool) []PR {
	var out []PR
	for _, p := range prs {
		if all || !p.Own {
			out = append(out, p)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		ni, nj := out[i].Status == "needs you", out[j].Status == "needs you"
		if ni != nj {
			return ni
		}
		return out[i].Updated.After(out[j].Updated)
	})
	return out
}

func Age(now, t time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

func WriteTable(w io.Writer, prs []PR, now time.Time) error {
	if len(prs) == 0 {
		_, err := fmt.Fprintln(w, "no open pull requests")
		return err
	}
	width := 0
	for _, p := range prs {
		width = max(width, len(p.Repo)+len(fmt.Sprint(p.Number))+1)
	}
	if _, err := fmt.Fprintf(w, "%-10s %-*s %-5s %-9s %-18s %s\n", "STATUS", width, "PULL REQUEST", "AGE", "CHECKS", "REVIEW", "TITLE"); err != nil {
		return err
	}
	for _, p := range prs {
		review := strings.ReplaceAll(p.Review, "_", " ")
		if review == "" {
			review = "-"
		}
		ref := fmt.Sprintf("%s#%d", p.Repo, p.Number)
		if _, err := fmt.Fprintf(w, "%-10s %-*s %-5s %-9s %-18s %s\n", p.Status, width, ref, Age(now, p.Updated), p.Checks, review, trunc(p.Title, 60)); err != nil {
			return err
		}
		if len(p.Problems) > 0 {
			if _, err := fmt.Fprintf(w, "%-10s %s\n", "", "-> "+strings.Join(p.Problems, ", ")); err != nil {
				return err
			}
		}
	}
	return nil
}

func WriteJSON(w io.Writer, prs []PR) error {
	if prs == nil {
		prs = []PR{}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(prs)
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
