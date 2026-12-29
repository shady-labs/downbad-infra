package githubimport

import (
	"context"
	"encoding/base64"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
)

var revisionPattern = regexp.MustCompile(`^[a-f0-9]{40}$`)

func (s *scopedRepo) ref(ctx context.Context, branch string) (string, error) {
	if branch == "" || strings.Contains(branch, "..") || strings.HasPrefix(branch, "/") || strings.Contains(branch, "//") {
		return "", ErrChanged
	}
	var ref struct {
		Ref    string
		Object struct{ Type, SHA string }
	}
	if err := s.call(ctx, "/git/ref/heads/"+strings.ReplaceAll(url.PathEscape(branch), "%2F", "/"), nil, &ref); err != nil {
		return "", err
	}
	if ref.Ref != "refs/heads/"+branch || ref.Object.Type != "commit" || !revisionPattern.MatchString(ref.Object.SHA) {
		return "", ErrChanged
	}
	return ref.Object.SHA, nil
}

func (g *github) Head(ctx context.Context, r Repo) (string, error) {
	s, err := g.scope(ctx, r, map[string]string{"contents": "read"})
	if err != nil {
		return "", err
	}
	return s.ref(ctx, r.Branch)
}

const maxBlob = 128 << 10

type gitEntry struct {
	Path, Type, Mode, SHA string
	Size                  int
}
type gitSource struct {
	g        *github
	repo     Repo
	revision string
	once     sync.Once
	err      error
	s        *scopedRepo
	files    map[string]gitEntry
	paths    []string
}

func (g *github) Source(repo Repo, sha string) Source {
	return &gitSource{g: g, repo: repo, revision: sha}
}

func (src *gitSource) load(ctx context.Context) error {
	if !revisionPattern.MatchString(src.revision) {
		return ErrChanged
	}
	s, err := src.g.scope(ctx, src.repo, map[string]string{"contents": "read"})
	if err != nil {
		return err
	}
	src.s = s
	src.files, err = s.tree(ctx, src.revision)
	if err != nil {
		return err
	}
	for _, e := range src.files {
		p := e.Path
		if e.Type == "tree" {
			p += "/"
		}
		src.paths = append(src.paths, p)
	}
	sort.Strings(src.paths)
	return nil
}

func (s *scopedRepo) tree(ctx context.Context, sha string) (map[string]gitEntry, error) {
	var tree struct {
		Truncated bool
		Tree      []gitEntry
	}
	if err := s.call(ctx, "/git/trees/"+sha+"?recursive=1", nil, &tree); err != nil {
		return nil, err
	}
	if tree.Truncated || len(tree.Tree) > 10000 {
		return nil, ErrLarge
	}
	if tree.Tree == nil {
		return nil, ErrChanged
	}
	files := make(map[string]gitEntry, len(tree.Tree))
	for _, e := range tree.Tree {
		if _, ok := files[e.Path]; ok {
			return nil, ErrChanged
		}
		files[e.Path] = e
	}
	return files, nil
}

func (src *gitSource) Paths(ctx context.Context) ([]string, error) {
	src.once.Do(func() { src.err = src.load(ctx) })
	if src.err != nil {
		return nil, src.err
	}
	return append([]string(nil), src.paths...), nil
}

func (src *gitSource) Read(ctx context.Context, name string) (string, error) {
	src.once.Do(func() { src.err = src.load(ctx) })
	if src.err != nil {
		return "", src.err
	}
	e, ok := src.files[name]
	if !ok {
		return "", ErrMissing
	}
	if e.Type != "blob" || e.Mode != "100644" && e.Mode != "100755" {
		return "", ErrChanged
	}
	if e.Size > maxBlob {
		return "", ErrLarge
	}
	return src.s.blob(ctx, e.SHA)
}

// Read only a regular blob ID from the reviewed tree. The contents endpoint
// can dereference symlinks, including links to files outside the read set.
func (s *scopedRepo) blob(ctx context.Context, sha string) (string, error) {
	if !revisionPattern.MatchString(sha) {
		return "", ErrChanged
	}
	var result struct {
		SHA, Encoding, Content string
		Size                   int
	}
	if err := s.call(ctx, "/git/blobs/"+sha, nil, &result); err != nil {
		return "", err
	}
	if result.SHA != sha || result.Encoding != "base64" {
		return "", ErrChanged
	}
	if result.Size > maxBlob || len(result.Content) > 2*maxBlob {
		return "", ErrLarge
	}
	raw, err := base64.StdEncoding.DecodeString(result.Content)
	if err != nil || len(raw) != result.Size {
		return "", ErrChanged
	}
	return string(raw), nil
}
