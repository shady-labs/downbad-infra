package githubimport

import (
	"slices"
	"testing"
)

func TestResumeReviewedTemplates(t *testing.T) {
	j := job{Service: Service{Kind: "pr", Root: "apps/store", Framework: "Next.js", Route: healthPath}, Base: testBase}
	for _, version := range []patchVersion{markedPatch, unmarkedPatch, originalPatch} {
		var files []File
		var diff string
		var err error
		switch version {
		case markedPatch:
			files, diff, err = proposal(7, j.Base, j.Service)
		case unmarkedPatch:
			files, diff, err = Template(j.Service)
		case originalPatch:
			files, diff, err = renderTemplate(j.Service, originalHandler, originalTest)
		}
		if err != nil {
			t.Fatal(err)
		}
		j.Patch = hash(diff)
		got, v, err := j.reviewedFiles(7)
		if err != nil || v != version || !slices.Equal(got, files) {
			t.Fatalf("review %d changed on resume: %v", version, err)
		}
	}
	j.Patch = hash("unreviewed")
	if _, _, err := j.reviewedFiles(7); err != ErrChanged {
		t.Fatal("unexpected patch accepted")
	}
}
