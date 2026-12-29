package githubimport

import (
	"context"
	"errors"
	"time"
)

type Account struct {
	Installation int64  `json:"installation"`
	Login        string `json:"login"`
}
type Repo struct {
	homepage     string // Selected repository only. Never serialize raw GitHub metadata.
	ID           int64  `json:"id"`
	Installation int64  `json:"installation"`
	Name         string `json:"name"` // owner/name
	Private      bool   `json:"private"`
	Language     string `json:"language,omitempty"`
	Branch       string `json:"branch"`
	Write        bool   `json:"write"` // app and current user can write
}
type Credentials struct {
	Access, Refresh string
	Expires         time.Time
	UserID          int64
}
type File struct{ Path, Content string }
type Pull struct {
	Number               int
	URL, State, MergeSHA string
} // open,closed,merged
type Deployment struct {
	ID         int64
	State, URL string
	Build      string // Vercel build fingerprint. Never suggest its temporary hostname.
} // success, failure, pending or empty; exact SHA and production only
type Source interface {
	Paths(ctx context.Context) ([]string, error)
	Read(ctx context.Context, path string) (string, error) // ErrMissing if absent
}
type Provider interface {
	AuthURL(state, challenge string) string
	Exchange(ctx context.Context, code, verifier string) (Credentials, error)
	Refresh(ctx context.Context, previous Credentials) (Credentials, error)
	Accounts(ctx context.Context, cred Credentials) ([]Account, error)
	Repos(ctx context.Context, cred Credentials, installation int64) ([]Repo, error)
	Repository(ctx context.Context, cred Credentials, installation, id int64) (Repo, error)
	Head(ctx context.Context, repo Repo) (string, error)
	Source(repo Repo, sha string) Source
	OpenPull(ctx context.Context, repo Repo, sha, branch string, files []File) (Pull, error)
	Pull(ctx context.Context, repo Repo, number int, branch, baseSHA string, files []File) (Pull, error)
	Deployment(ctx context.Context, repo Repo, sha string) (Deployment, error)
}

var (
	ErrMissing     = errors.New("missing")
	ErrAccess      = errors.New("access")
	ErrExpired     = errors.New("expired")
	ErrRate        = errors.New("rate")
	ErrChanged     = errors.New("changed")
	ErrUnavailable = errors.New("unavailable")
	ErrLarge       = errors.New("large")
)

type Service struct {
	Root      string `json:"root"` // "." for repo root
	Framework string `json:"framework"`
	Route     string `json:"route,omitempty"` // existing path or proposed path
	Kind      string `json:"kind"`            // existing, pr, manual, worker
}
