package githubimport

import "time"

func (s *session) advance(j *job, r Repo, manual bool) error {
	if !r.Write || j.Kind != "pr" {
		return ErrAccess
	}
	if time.Now().UnixMilli()-j.Started > importLifetime.Milliseconds() {
		return ErrChanged
	}
	files, version, err := j.reviewedFiles(r.ID)
	if err != nil {
		return err
	}
	p, err := s.setupPull(j, r, files)
	if err != nil {
		return err
	}
	switch p.State {
	case "closed":
		j.State = "closed"
		return nil
	case "open":
		j.State = "review"
		return nil
	case "merged":
		if p.MergeSHA == "" || j.Merge != "" && p.MergeSHA != j.Merge {
			return ErrChanged
		}
		j.Merge = p.MergeSHA
		if j.MergedAt == 0 {
			j.MergedAt = time.Now().UnixMilli()
		}
	default:
		return ErrChanged
	}
	if err := s.requireHead(r, j.Merge); err != nil {
		return err
	}
	src := s.Source(r, j.Merge)
	for _, f := range files {
		content, e := src.Read(s.ctx, f.Path)
		if e != nil {
			return e
		}
		if content != f.Content {
			return ErrChanged
		}
	}
	wait, err := s.deploymentState(j, r, version, manual)
	if err != nil {
		return err
	}
	if wait != "" {
		j.State = wait
		return nil
	}
	// A public request can outlive either this merge or the user's write access.
	if err := s.requireHead(r, j.Merge); err != nil {
		return err
	}
	fresh, e := s.Repository(s.ctx, s.cred, j.Installation, j.Repo)
	if e != nil {
		return e
	}
	if !fresh.Write || identity(fresh) != j.Identity {
		return ErrChanged
	}
	return s.activate(j)
}

func (s *session) setupPull(j *job, r Repo, files []File) (Pull, error) {
	if j.State != "opening" {
		return s.Pull(s.ctx, r, j.Number, j.Branch, j.Base, files)
	}
	if err := s.requireHead(r, j.Base); err != nil {
		return Pull{}, err
	}
	p, err := s.OpenPull(s.ctx, r, j.Base, j.Branch, files)
	if err == nil {
		j.Number = p.Number
	}
	return p, err
}

type patchVersion uint8

const (
	markedPatch patchVersion = iota
	unmarkedPatch
	originalPatch
)

// Resume existing reviews against the exact template the user approved.
func (j *job) reviewedFiles(repo int64) ([]File, patchVersion, error) {
	if files, diff, err := proposal(repo, j.Base, j.Service); err == nil && hash(diff) == j.Patch {
		return files, markedPatch, nil
	}
	if files, diff, err := Template(j.Service); err == nil && hash(diff) == j.Patch {
		return files, unmarkedPatch, nil
	}
	if files, diff, err := renderTemplate(j.Service, originalHandler, originalTest); err == nil && hash(diff) == j.Patch {
		return files, originalPatch, nil
	}
	return nil, 0, ErrChanged
}

// A nonempty state postpones activation. Explicit deployment failures and
// pending events take precedence over an endpoint that still serves old code.
func (s *session) deploymentState(j *job, r Repo, version patchVersion, manual bool) (string, error) {
	d, err := s.Deployment(s.ctx, r, j.Merge)
	if err != nil {
		return "", err
	}
	j.Deployment = d.ID
	switch d.State {
	case "pending":
		return "deployment", nil
	case "failure":
		return "failed", nil
	case "success":
		if d.Build == "" && origin(d.URL) != origin(j.Target) {
			return "", ErrChanged
		}
	}
	ok, build, marker := s.check(s.ctx, j.Target)
	expected := setupMarker(r.ID, j.Base, j.Service)
	match := version == markedPatch && ok && (marker == expected || marker == hash(expected+":"+j.Merge))
	if version == markedPatch && marker != "" && !match {
		return "deployment", nil
	}
	if d.Build != "" && build != d.Build {
		// With system variables off only the per-proposal marker is available.
		markerOnly := match && marker == expected && build == ""
		oldReview := version == originalPatch && manual && ok && build == ""
		if !markerOnly && !oldReview {
			if version == originalPatch {
				return "manual", nil
			}
			return "deployment", nil
		}
	}
	if !ok || d.State == "" && !match && !manual {
		if time.Since(time.UnixMilli(j.MergedAt)) < 2*time.Minute {
			return "deployment", nil
		}
		return "manual", nil
	}
	return "", nil
}
