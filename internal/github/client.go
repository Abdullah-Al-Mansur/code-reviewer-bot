// Package github wraps the parts of the GitHub API the reviewer needs:
// authenticating as a GitHub App, fetching PR metadata, fetching the diff,
// posting inline review comments, and submitting a summary comment.
package github

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/go-github/v62/github"
)

// Client is the thin wrapper the reviewer uses. Internally it mints an App
// installation token on demand and refreshes it ~10 minutes before expiry.
type Client struct {
	appID          int64
	installationID int64
	privateKey     *rsa.PrivateKey

	raw *github.Client

	token       string
	tokenExpiry time.Time
}

// NewClient constructs a Client. The private key may be a PEM string or a
// path to a PEM file (the env var often contains escaped newlines or a path).
func NewClient(appID int64, installationID int64, privateKeyPEM string) (*Client, error) {
	pemBytes, err := readPEM(privateKeyPEM)
	if err != nil {
		return nil, fmt.Errorf("read private key: %w", err)
	}
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("private key is not valid PEM")
	}
	parsedKey, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		// Fall back to PKCS8.
		k, err2 := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err2 != nil {
			return nil, fmt.Errorf("parse private key (pkcs1: %v, pkcs8: %v)", err, err2)
		}
		rsaKey, ok := k.(*rsa.PrivateKey)
		if !ok {
			return nil, errors.New("private key is not RSA")
		}
		parsedKey = rsaKey
	}

	return &Client{
		appID:          appID,
		installationID: installationID,
		privateKey:     parsedKey,
		raw:            github.NewClient(nil).WithAuthToken("placeholder"),
	}, nil
}

func readPEM(s string) ([]byte, error) {
	if strings.Contains(s, "-----BEGIN") {
		return []byte(s), nil
	}
	// Treat as a file path.
	if _, err := os.Stat(s); err == nil {
		return os.ReadFile(s)
	}
	return nil, fmt.Errorf("private key is neither inline PEM nor a readable file: %q", s)
}

// Token returns a valid installation token, minting or refreshing as needed.
func (c *Client) Token(ctx context.Context) (string, error) {
	if c.token != "" && time.Until(c.tokenExpiry) > 10*time.Minute {
		return c.token, nil
	}

	jwtToken, err := c.mintAppJWT()
	if err != nil {
		return "", fmt.Errorf("mint app JWT: %w", err)
	}

	transport := &github.BasicAuthTransport{
		Username: "x-access-token",
		Password: jwtToken,
	}
	tmp := github.NewClient(&http.Client{Transport: transport})
	tok, _, err := tmp.Apps.CreateInstallationToken(ctx, c.installationID, nil)
	if err != nil {
		return "", fmt.Errorf("create installation token: %w", err)
	}
	c.token = tok.GetToken()
	c.tokenExpiry = tok.GetExpiresAt().Time
	c.raw = github.NewClient(nil).WithAuthToken(c.token)
	return c.token, nil
}

func (c *Client) mintAppJWT() (string, error) {
	now := time.Now()
	claims := jwt.RegisteredClaims{
		Issuer:    strconv.FormatInt(c.appID, 10),
		IssuedAt:  jwt.NewNumericDate(now.Add(-30 * time.Second)),
		ExpiresAt: jwt.NewNumericDate(now.Add(9 * time.Minute)),
	}
	t := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	return t.SignedString(c.privateKey)
}

// PR is the subset of PR fields the reviewer cares about.
type PR struct {
	Number    int
	Title     string
	Body      string
	Author    string
	BaseRef   string
	HeadRef   string
	HeadSHA   string
	IsDraft   bool
	Files     []FileInfo
	Additions int
	Deletions int
}

// FileInfo is the per-file metadata we need before parsing the patch.
type FileInfo struct {
	Path      string
	SHA       string
	Status    string
	Additions int
	Deletions int
	Patch     string
}

// FetchPR loads the PR and its files (including the patch) in two API calls.
func (c *Client) FetchPR(ctx context.Context, owner, repo string, number int) (*PR, error) {
	if _, err := c.Token(ctx); err != nil {
		return nil, err
	}

	pr, _, err := c.raw.PullRequests.Get(ctx, owner, repo, number)
	if err != nil {
		return nil, fmt.Errorf("get PR: %w", err)
	}
	files, _, err := c.raw.PullRequests.ListFiles(ctx, owner, repo, number, &github.ListOptions{
		PerPage: 100,
	})
	if err != nil {
		return nil, fmt.Errorf("list PR files: %w", err)
	}

	out := &PR{
		Number:    pr.GetNumber(),
		Title:     pr.GetTitle(),
		Body:      pr.GetBody(),
		Author:    pr.GetUser().GetLogin(),
		BaseRef:   pr.GetBase().GetRef(),
		HeadRef:   pr.GetHead().GetRef(),
		HeadSHA:   pr.GetHead().GetSHA(),
		IsDraft:   pr.GetDraft(),
		Additions: pr.GetAdditions(),
		Deletions: pr.GetDeletions(),
	}
	for _, f := range files {
		out.Files = append(out.Files, FileInfo{
			Path:      f.GetFilename(),
			SHA:       f.GetSHA(),
			Status:    f.GetStatus(),
			Additions: f.GetAdditions(),
			Deletions: f.GetDeletions(),
			Patch:     f.GetPatch(),
		})
	}
	return out, nil
}

// IsReviewerRequested returns true if `login` is in the PR's list of
// requested reviewers.
func (c *Client) IsReviewerRequested(ctx context.Context, owner, repo string, number int, login string) (bool, error) {
	if _, err := c.Token(ctx); err != nil {
		return false, err
	}
	rr, _, err := c.raw.PullRequests.ListReviewers(ctx, owner, repo, number, nil)
	if err != nil {
		return false, fmt.Errorf("list reviewers: %w", err)
	}
	for _, u := range rr.Users {
		if u.GetLogin() == login {
			return true, nil
		}
	}
	return false, nil
}

// PostInlineComment posts a single inline review comment anchored to a
// specific line on the diff (right side).
func (c *Client) PostInlineComment(ctx context.Context, owner, repo string, number int, commitID, path string, line int, body string) error {
	if _, err := c.Token(ctx); err != nil {
		return err
	}
	_, _, err := c.raw.PullRequests.CreateComment(ctx, owner, repo, number, &github.PullRequestComment{
		CommitID: github.String(commitID),
		Path:     github.String(path),
		Line:     github.Int(line),
		Side:     github.String("RIGHT"),
		Body:     github.String(body),
	})
	return err
}

// PostSummary posts a top-level PR comment (not anchored to a line).
func (c *Client) PostSummary(ctx context.Context, owner, repo string, number int, body string) error {
	if _, err := c.Token(ctx); err != nil {
		return err
	}
	_, _, err := c.raw.Issues.CreateComment(ctx, owner, repo, number, &github.IssueComment{
		Body: github.String(body),
	})
	return err
}
