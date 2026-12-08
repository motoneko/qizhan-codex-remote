package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func reviewFixture(t *testing.T, provider string) (*Agent, repository, string, string) {
	t.Helper()
	a, r := repoFixture(t)
	ctx := context.Background()
	r.Provider = provider
	if provider == "gitcode" {
		if _, err := repoCommand(ctx, r.Cwd, "git", "remote", "set-url", "origin", "https://gitcode.com/test/repo.git"); err != nil {
			t.Fatal(err)
		}
		credentials := filepath.Join(t.TempDir(), "fixture-credentials")
		if err := os.WriteFile(credentials, []byte("https://fixture:fixture-review-secret@gitcode.com\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := repoCommand(ctx, r.Cwd, "git", "config", "credential.helper", "store --file=\""+filepath.ToSlash(credentials)+"\""); err != nil {
			t.Fatal(err)
		}
	} else {
		t.Setenv("GH_TOKEN", "fixture-review-secret")
	}
	file := filepath.Join(r.Cwd, "review.txt")
	if err := os.WriteFile(file, []byte("\n\n  before\n  stable\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "review.txt"}, {"commit", "-m", "base"}} {
		if _, err := repoCommand(ctx, r.Cwd, "git", args...); err != nil {
			t.Fatal(err)
		}
	}
	base, err := repoCommand(ctx, r.Cwd, "git", "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("\n\n  after\n  stable\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "review.txt"}, {"commit", "-m", "change"}} {
		if _, err := repoCommand(ctx, r.Cwd, "git", args...); err != nil {
			t.Fatal(err)
		}
	}
	head, err := repoCommand(ctx, r.Cwd, "git", "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	return a, r, base, head
}
func TestInlineReviewUsesCodeLocationLocalCredentialsAndExactSource(t *testing.T) {
	for _, provider := range []string{"github", "gitcode"} {
		t.Run(provider, func(t *testing.T) {
			a, r, base, head := reviewFixture(t, provider)
			old := http.DefaultTransport
			t.Cleanup(func() { http.DefaultTransport = old })
			posted := map[string]any{}
			writes := 0
			http.DefaultTransport = repositoryTransportFunc(func(req *http.Request) (*http.Response, error) {
				if req.URL.Host != "api."+r.host() || req.Header.Get("Authorization") != "Bearer fixture-review-secret" {
					t.Error("wrong credential destination")
				}
				if strings.Contains(req.URL.RawQuery, "secret") {
					t.Error("credential in URL")
				}
				endpoint := strings.TrimPrefix(req.URL.Path, "/api/v5")
				body := fmt.Sprintf(`{"head":{"sha":%q},"base":{"sha":%q}}`, head, base)
				if req.Method == "POST" {
					writes++
					if endpoint != "/repos/test/repo/pulls/9/comments" {
						t.Error("posted to discussion instead of code", endpoint)
					}
					if err := json.NewDecoder(req.Body).Decode(&posted); err != nil {
						t.Fatal(err)
					}
					body = `{"id":42,"html_url":"https://example.test/review"}`
				}
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
			})
			p := map[string]any{"cwd": r.Cwd, "provider": r.Provider, "owner": r.Owner, "repo": r.Name, "action": "review-comment", "number": float64(9), "sha": head, "path": "review.txt", "line": float64(3), "body": "minor · one merged, qualified finding", "marker": "12345678-1234-1234-1234-123456789012-0"}
			if err := ValidateRPC(RPC{Method: "bridge/repo/write", Params: Raw(p)}); err != nil {
				t.Fatal(err)
			}
			result := a.repositoryCall(context.Background(), "bridge/repo/write", p)
			if result.Error != nil {
				t.Fatal(result.Error)
			}
			if writes != 1 || posted["path"] != "review.txt" {
				t.Fatal("missing anchored comment", posted)
			}
			body := str(posted["body"])
			if !strings.Contains(body, "\n  after\n  stable\n") || !strings.Contains(body, head) || !strings.Contains(body, "#L3") || strings.Contains(body, "fixture-review-secret") {
				t.Fatal("source quotation or credential isolation failed", body)
			}
			if provider == "github" {
				if posted["commit_id"] != head || posted["line"] != float64(3) || posted["side"] != "RIGHT" {
					t.Fatal("wrong GitHub anchor", posted)
				}
			} else {
				if posted["position"] != float64(3) || posted["position_type"] != "text" {
					t.Fatal("wrong GitCode anchor", posted)
				}
			}
			// A readonly caller and invalid paths/anchors cannot publish anything.
			if a.repositoryCall(context.Background(), "bridge/repo/read", p).Error == nil {
				t.Fatal("read method wrote review")
			}
			for _, bad := range []string{"../outside", "/absolute", ".", "dir/../review.txt"} {
				p["path"] = bad
				if a.repositoryCall(context.Background(), "bridge/repo/write", p).Error == nil {
					t.Fatal("bad path allowed", bad)
				}
			}
			p["path"] = "review.txt"
			p["line"] = float64(999)
			if a.repositoryCall(context.Background(), "bridge/repo/write", p).Error == nil {
				t.Fatal("invalid line allowed")
			}
			p["line"] = float64(3)
			p["sha"] = strings.Repeat("c", 40)
			if a.repositoryCall(context.Background(), "bridge/repo/write", p).Error == nil {
				t.Fatal("stale head allowed")
			}
			if writes != 1 {
				t.Fatal("invalid review caused external writes", writes)
			}
		})
	}
}
