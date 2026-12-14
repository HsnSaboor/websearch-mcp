package fetch

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/HsnSaboor/websearch-mcp/internal/httpx"
)

var githubRepoPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)^(?:https?://)?(?:www\.)?github\.com/([^/\s]+)/([^/\s]+)`),
	regexp.MustCompile(`(?i)^git@github\.com:([^/\s]+)/([^/\s]+?)(?:\.git)?$`),
	regexp.MustCompile(`(?i)^ssh://git@github\.com/([^/\s]+)/([^/\s]+?)(?:\.git)?$`),
}

var readmeCandidates = []string{
	"README.md", "README.mdx", "README.markdown", "README", "README.txt",
	"readme.md", "readme.mdx", "readme.markdown", "readme", "readme.txt",
}

// GithubRepo extracts owner and repo from the URL forms accepted by
// open-websearch.
func GithubRepo(raw string) (owner, repo string, ok bool) {
	raw = strings.TrimSpace(raw)
	for _, re := range githubRepoPatterns {
		m := re.FindStringSubmatch(raw)
		if m == nil {
			continue
		}
		owner = m[1]
		repo = strings.TrimSuffix(m[2], ".git")
		repo = strings.SplitN(repo, "#", 2)[0]
		repo = strings.SplitN(repo, "?", 2)[0]
		if owner != "" && repo != "" {
			return owner, repo, true
		}
	}
	return "", "", false
}

// GithubReadme fetches the first README candidate from a repository.
func (f *Fetcher) GithubReadme(ctx context.Context, rawURL string) (string, error) {
	owner, repo, ok := GithubRepo(rawURL)
	if !ok {
		return "", fmt.Errorf("URL must be a GitHub repository URL")
	}
	ctx, cancel := context.WithTimeout(ctx, f.cfg.FetchTimeout)
	defer cancel()
	var lastErr error
	for _, name := range readmeCandidates {
		endpoint := fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/HEAD/%s", url.PathEscape(owner), url.PathEscape(repo), name)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return "", err
		}
		req.Header = f.client.Headers()
		resp, err := f.client.Do(req)
		if err != nil {
			lastErr = err
			break
		}
		body, err := httpx.ReadBody(resp, 2<<20)
		if err != nil {
			lastErr = err
			continue
		}
		switch resp.StatusCode {
		case http.StatusOK:
			if strings.TrimSpace(string(body)) != "" {
				return string(body), nil
			}
		case http.StatusNotFound:
			continue
		default:
			lastErr = fmt.Errorf("github: HTTP %d", resp.StatusCode)
			return "", lastErr
		}
	}
	if lastErr != nil {
		return "", lastErr
	}
	return "", fmt.Errorf("README not found for %s/%s", owner, repo)
}
