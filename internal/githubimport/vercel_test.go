package githubimport

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestVercelDeployment(t *testing.T) {
	const bot = `{"id":35613825,"login":"vercel[bot]","type":"Bot"}`
	const other = `{"id":100,"login":"vercel[bot]","type":"Bot"}`
	const host = "fixture-2h1mpqsgd-team.vercel.app"
	actor, author, env, original, state, target := bot, bot, "Production", "Production", "success", "https://"+host
	transient := false
	g := fakeGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case testRepoPath + "/deployments":
			fmt.Fprintf(w, `[{"id":4,"environment":"%s","original_environment":"%s","sha":"%s","production_environment":false,"transient_environment":%t,"creator":%s}]`, env, original, testHead, transient, actor)
		case testRepoPath + "/deployments/4/statuses":
			if r.URL.Query().Get("per_page") != "1" {
				t.Fatal("expected latest status only")
			}
			fmt.Fprintf(w, `[{"environment":"%s","creator":%s,"state":"%s","environment_url":"%s"}]`, env, author, state, target)
		default:
			t.Fatal("unexpected request")
		}
	})
	check := func(want string) {
		t.Helper()
		d, err := g.Deployment(t.Context(), sampleRepo(), testHead)
		if err != nil || d.State != want || d.URL != "" || (want == "success" && d.Build != hash("pninefive:"+host+":"+testHead)) || (want != "success" && d.Build != "") {
			t.Fatalf("%s: %+v %v", want, d, err)
		}
	}
	check("success")
	env = "Preview"
	check("")
	env = "Production"
	transient = true
	check("")
	transient = false
	actor = other
	check("")
	actor = bot
	author = other
	check("pending")
	author = bot
	original = "Preview"
	check("pending")
	original = "Production"
	state = "inactive"
	check("failure")
	state = "success"
	for _, bad := range []string{"https://vercel.com/project", "https://" + host + ".example.com", "http://" + host, "https://" + host + "/redirect", "https://a.b.vercel.app", "https://" + host + "?token=example"} {
		target = bad
		check("pending")
	}
}

func TestReviewedOriginalTemplate(t *testing.T) {
	s := Service{Framework: "Next.js", Root: ".", Kind: "pr", Route: healthPath}
	old, diff, err := renderTemplate(s, originalHandler, originalTest)
	if err != nil || !validPlan(sampleRepo(), testBase, testBranch, old) {
		t.Fatal("original approved template invalidated")
	}
	next, updated, err := Template(s)
	if err != nil || hash(updated) == hash(diff) || !strings.Contains(next[0].Content, "X-Pninefive-Build") {
		t.Fatal("new review not distinct")
	}
	old[1] = next[1]
	if validPlan(sampleRepo(), testBase, testBranch, old) {
		t.Fatal("accepted mixed template")
	}
}

func TestAllWorkspacesOptIn(t *testing.T) {
	c := config{Provider: &fakeApp{}}
	for _, set := range [][]string{nil, {""}, {"pilot", "*"}, {" *"}, {"pilot"}} {
		c.allowed = set
		if c.enabled("member") {
			t.Fatal("unintended public rollout", set)
		}
	}
	c.allowed = []string{"*"}
	if !c.enabled("member") || c.enabled("") {
		t.Fatal("wildcard did not require a workspace")
	}
	c.Provider = nil
	if c.enabled("member") {
		t.Fatal("unconfigured provider")
	}
}
func TestSetupMarkerAndPreview(t *testing.T) {
	s := Service{Root: ".", Framework: "Next.js", Route: healthPath, Kind: "pr"}
	r := sampleRepo()
	files, _, err := proposal(r.ID, testBase, s)
	if err != nil || !validPlan(r, testBase, testBranch, files) || validPlan(r, testHead, testBranch, files) {
		t.Fatal("proposal binding", err)
	}
	r.ID++
	if validPlan(r, testBase, testBranch, files) {
		t.Fatal("accepted other repository")
	}
	for _, u := range []string{"https://site-git-feature-team.vercel.app", "https://site-1abcdef23-team.vercel.app", "https://site-git-main-team.vercel.app."} {
		if origin(u) != "" {
			t.Fatal("temporary Vercel URL", u)
		}
	}
	if origin("https://site.vercel.app/api/health") != "https://site.vercel.app" {
		t.Fatal("stable alias")
	}
}
