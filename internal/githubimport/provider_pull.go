package githubimport

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

var importBranch = regexp.MustCompile(`^pninefive/health-[a-f0-9]{24}$`)

func validPlan(repo Repo, base, branch string, files []File) bool {
	if !revisionPattern.MatchString(base) || !importBranch.MatchString(branch) || repo.Branch == branch || len(files) != 2 {
		return false
	}
	root, ok := strings.CutSuffix(files[0].Path, "app/api/health/route.js")
	if !ok || root != "" && !strings.HasSuffix(root, "/") {
		return false
	}
	for _, framework := range []string{"Next.js", "Next.js (src/app)"} {
		prefix := root
		if framework != "Next.js" {
			prefix = strings.TrimSuffix(root, "src/")
		}
		prefix = strings.TrimSuffix(prefix, "/")
		if prefix == "" {
			prefix = "."
		}
		service := Service{Root: prefix, Framework: framework, Kind: "pr", Route: healthPath}
		expected, _, err := proposal(repo.ID, base, service)
		if err == nil && files[0].Content == healthHandler {
			expected, _, err = Template(service)
		}
		if err == nil && files[0].Content == originalHandler {
			expected, _, err = renderTemplate(service, originalHandler, originalTest)
		}
		if err == nil && files[0] == expected[0] && files[1] == expected[1] {
			return true
		}
	}
	return false
}

type pullRef struct {
	Ref, SHA string
	Repo     struct{ ID int64 }
}
type pullInfo struct {
	Number     int
	Head, Base pullRef
	State      string
	Merged     bool
	MergeSHA   string `json:"merge_commit_sha"`
}
type commitInfo struct {
	SHA     string
	Tree    struct{ SHA string }
	Parents []struct{ SHA string }
}

// Compare complete trees, including file modes. GitHub's diff display can
// truncate large changes. Never trust the branch name alone on a retry.
func (s *scopedRepo) verifyCommit(ctx context.Context, head, base string, files []File) error {
	if !revisionPattern.MatchString(head) {
		return ErrChanged
	}
	// The create operation may inspect the same immutable commit again
	// after publishing the ref and after opening the PR. Cache for this call only.
	if s.verified == head {
		return nil
	}
	var commit commitInfo
	if err := s.call(ctx, "/git/commits/"+head, nil, &commit); err != nil {
		return err
	}
	if commit.SHA != head || len(commit.Parents) != 1 || commit.Parents[0].SHA != base {
		return ErrChanged
	}
	before, err := s.tree(ctx, base)
	if err != nil {
		return err
	}
	after, err := s.tree(ctx, head)
	if err != nil {
		return err
	}
	for _, f := range files {
		e, ok := after[f.Path]
		if _, exists := before[f.Path]; exists || !ok || e.Mode != "100644" || e.Type != "blob" || e.Size != len(f.Content) {
			return ErrChanged
		}
		body, err := s.blob(ctx, e.SHA)
		if err != nil {
			return err
		}
		if body != f.Content {
			return ErrChanged
		}
		delete(after, f.Path)
	}
	for name, e := range after {
		old, exists := before[name]
		if e.Type == "tree" {
			if !exists && strings.HasPrefix(files[0].Path, name+"/") {
				continue
			}
			if old.Type != "tree" || old.Mode != e.Mode {
				return ErrChanged
			}
		} else if !exists || old != e {
			return ErrChanged
		}
		delete(before, name)
	}
	if len(before) != 0 {
		return ErrChanged
	}
	s.verified = head
	return nil
}

func (g *github) Pull(ctx context.Context, r Repo, number int, branch, base string, files []File) (Pull, error) {
	if number <= 0 || !validPlan(r, base, branch, files) {
		return Pull{}, ErrChanged
	}
	s, err := g.scope(ctx, r, map[string]string{"contents": "read", "pull_requests": "read"})
	if err != nil {
		return Pull{}, err
	}
	return s.pull(ctx, number, branch, base, files)
}

func (s *scopedRepo) pull(ctx context.Context, number int, branch, base string, files []File) (Pull, error) {
	var p pullInfo
	if err := s.call(ctx, fmt.Sprintf("/pulls/%d", number), nil, &p); err != nil {
		return Pull{}, err
	}
	if p.Number != number || p.Head.Repo.ID != s.repo.ID || p.Base.Repo.ID != s.repo.ID || p.Head.Ref != branch || p.Base.Ref != s.repo.Branch {
		return Pull{}, ErrChanged
	}
	result := Pull{Number: number, URL: fmt.Sprintf("https://github.com/%s/pull/%d", s.repo.Name, number), State: p.State}
	if p.State == "closed" && !p.Merged {
		return result, nil
	}
	if p.Merged {
		if p.State != "closed" || !revisionPattern.MatchString(p.MergeSHA) {
			return Pull{}, ErrChanged
		}
		result.State = "merged"
		result.MergeSHA = p.MergeSHA
	} else if p.State != "open" || p.Base.SHA != base {
		return Pull{}, ErrChanged
	}
	if err := s.verifyCommit(ctx, p.Head.SHA, base, files); err != nil {
		return Pull{}, err
	}
	return result, nil
}

func (s *scopedRepo) findPull(ctx context.Context, branch, base string, files []File) (Pull, error) {
	owner, _, _ := strings.Cut(s.repo.Name, "/")
	q := url.Values{"state": {"all"}, "head": {owner + ":" + branch}, "per_page": {"2"}}
	var matches []pullInfo
	if err := s.call(ctx, "/pulls?"+q.Encode(), nil, &matches); err != nil {
		return Pull{}, err
	}
	if len(matches) == 0 {
		return Pull{}, nil
	}
	if len(matches) != 1 || matches[0].Number <= 0 {
		return Pull{}, ErrChanged
	}
	return s.pull(ctx, matches[0].Number, branch, base, files)
}

const pullTitle = "Add a minimal production health endpoint"

func (g *github) OpenPull(ctx context.Context, r Repo, base, branch string, files []File) (Pull, error) {
	if !r.Write {
		return Pull{}, ErrAccess
	}
	if !validPlan(r, base, branch, files) {
		return Pull{}, ErrChanged
	}
	s, err := g.scope(ctx, r, map[string]string{"contents": "write", "pull_requests": "write"})
	if err != nil {
		return Pull{}, err
	}
	if p, err := s.findPull(ctx, branch, base, files); err != nil || p.Number != 0 {
		return p, err
	}
	current, err := s.ref(ctx, r.Branch)
	if err != nil {
		return Pull{}, err
	}
	if current != base {
		return Pull{}, ErrChanged
	}

	// Publish one new ref, never update, force-push or delete an existing ref.
	// A lost response is recovered through fresh reads on the next request.
	head, err := s.ref(ctx, branch)
	if err == ErrMissing {
		err = s.createBranch(ctx, branch, base, files)
		if err == nil || err == ErrChanged {
			head, err = s.ref(ctx, branch)
		}
	}
	if err != nil {
		return Pull{}, err
	}
	if err = s.verifyCommit(ctx, head, base, files); err != nil {
		return Pull{}, err
	}
	current, err = s.ref(ctx, r.Branch)
	if err != nil {
		return Pull{}, err
	}
	if current != base {
		return Pull{}, ErrChanged
	}
	checked, err := s.ref(ctx, branch)
	if err != nil {
		return Pull{}, err
	}
	if checked != head {
		return Pull{}, ErrChanged
	}
	body := fmt.Sprintf("Adds GET /api/health for an external availability check. Expect HTTP 200 and only `{\"ok\":true}`.\n\n- Handler: `%s`\n- Test: `%s`\n\nRun `node --experimental-default-type=module --test %s` locally and review CI before merging. pninefive did not run repository code.\n\nRollback by reverting this PR and pausing any check using the route.", files[0].Path, files[1].Path, files[1].Path)
	var p pullInfo
	err = s.call(ctx, "/pulls", map[string]string{"title": pullTitle, "body": body, "head": branch, "base": r.Branch}, &p)
	if err == ErrChanged {
		existing, e := s.findPull(ctx, branch, base, files)
		if e != nil || existing.Number != 0 {
			return existing, e
		}
	}
	if err != nil {
		return Pull{}, err
	}
	if p.Number <= 0 {
		return Pull{}, ErrUnavailable
	}
	return s.pull(ctx, p.Number, branch, base, files)
}

func (s *scopedRepo) createBranch(ctx context.Context, branch, base string, files []File) error {
	var commit commitInfo
	if err := s.call(ctx, "/git/commits/"+base, nil, &commit); err != nil {
		return err
	}
	if commit.SHA != base || !revisionPattern.MatchString(commit.Tree.SHA) {
		return ErrChanged
	}
	entries := []map[string]string{}
	for _, f := range files {
		entries = append(entries, map[string]string{"path": f.Path, "mode": "100644", "type": "blob", "content": f.Content})
	}
	var tree, created struct{ SHA string }
	if err := s.call(ctx, "/git/trees", map[string]any{"base_tree": commit.Tree.SHA, "tree": entries}, &tree); err != nil {
		return err
	}
	if !revisionPattern.MatchString(tree.SHA) {
		return ErrChanged
	}
	if err := s.call(ctx, "/git/commits", map[string]any{"message": pullTitle, "tree": tree.SHA, "parents": []string{base}}, &created); err != nil {
		return err
	}
	if !revisionPattern.MatchString(created.SHA) {
		return ErrChanged
	}
	if err := s.verifyCommit(ctx, created.SHA, base, files); err != nil {
		return err
	}
	current, err := s.ref(ctx, s.repo.Branch)
	if err != nil {
		return err
	}
	if current != base {
		return ErrChanged
	}
	var result struct{ Ref string }
	return s.call(ctx, "/git/refs", map[string]string{"ref": "refs/heads/" + branch, "sha": created.SHA}, &result)
}
