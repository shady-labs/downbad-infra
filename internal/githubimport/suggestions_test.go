package githubimport

import (
	"reflect"
	"testing"
)

func TestProductionSuggestions(t *testing.T) {
	services := []Service{{Root: ".", Kind: "pr", Route: healthPath}}
	d := Deployment{State: "success", URL: "https://shop.example.com/api/health"}
	m := map[string]packageHints{".": {homepage: "https://app.example.com/", productionURL: "https://SHOP.example.com:443/"}}
	got := productionSuggestions(services, "https://app.example.com", d, m)["."]
	want := []suggestion{{"https://shop.example.com", "deployment"}, {"https://app.example.com", "homepage"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
	for _, bad := range []Deployment{{State: "pending", URL: d.URL}, {State: "failure", URL: d.URL}, {State: "success", Build: "hash", URL: d.URL}} {
		if got := productionSuggestions(services, "", bad, nil); len(got) > 0 {
			t.Fatal(got)
		}
	}
	for _, raw := range []string{"http://api.example.com", "https://127.1", "https://10.0.0.1", "https://[::1]", "https://app.internal", "https://site.local", "https://user:secret@app.example.com", "https://app.example.com/?token=1", "https://app.example.com#", "https://app.example.com/docs", "https://github.com", "https://www.vercel.com", "https://site-git-feature-user.vercel.app", "https://site-f34567891-user.vercel.app", "https://site.vercel.app:", "https://%61pi.example.com"} {
		if got := suggestedOrigin(raw, healthPath); got != "" {
			t.Errorf("accepted %s as %s", raw, got)
		}
	}
}

func TestServiceLocalSuggestions(t *testing.T) {
	f := &discoveryFixture{files: map[string]string{
		"package.json":             `{"homepage":"https://root.example.com"}`,
		"apps/a/package.json":      `{"scripts":{"start":"node"},"pninefive":{"productionUrl":"https://a.vercel.app/"}}`,
		"apps/b/package.json":      `{"scripts":{"start":"node"},"homepage":123}`,
		"apps/worker/package.json": `{"scripts":{"worker":"node"},"homepage":"https://worker.example.com"}`,
		"apps/b/.env":              "SECRET",
	}}
	manifests := map[string]packageHints{}
	services, err := discover(t.Context(), f, manifests)
	if err != nil || len(services) != 3 || len(f.reads) != 4 {
		t.Fatal(err, services, f.reads)
	}
	got := productionSuggestions(services, "https://repo.example.com", Deployment{State: "success", URL: "https://other.example.com"}, manifests)
	if !reflect.DeepEqual(got, map[string][]suggestion{"apps/a": {{"https://a.vercel.app", "package"}}}) {
		t.Fatal(got)
	}
}
