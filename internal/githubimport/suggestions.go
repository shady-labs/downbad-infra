package githubimport

import (
	"encoding/json"
	"net/url"
	"strings"
)

type packageHints struct{ homepage, productionURL string }

// Ignore malformed optional fields without changing framework detection.
func readHints(p packageManifest) packageHints {
	var homepage string
	var config struct{ ProductionURL string }
	_ = json.Unmarshal(p.Homepage, &homepage)
	_ = json.Unmarshal(p.Pninefive, &config)
	return packageHints{homepage, config.ProductionURL}
}

type suggestion struct {
	Origin string `json:"origin"`
	Source string `json:"source"`
}

// Hints are for review only. No DNS lookups, fetching URLs, or reading
// additional files. Neither the plan nor deployment verification trusts them.
func productionSuggestions(services []Service, homepage string, deployment Deployment, manifests map[string]packageHints) map[string][]suggestion {
	result := make(map[string][]suggestion)
	for _, service := range services {
		if service.Kind == "worker" {
			continue
		}
		add := func(raw, source string) {
			candidate := suggestedOrigin(raw, service.Route)
			if candidate == "" {
				return
			}
			for _, v := range result[service.Root] {
				if v.Origin == candidate {
					return
				}
			}
			result[service.Root] = append(result[service.Root], suggestion{candidate, source})
		}
		// A repository-wide URL cannot disambiguate multiple services.
		if len(services) == 1 {
			if deployment.State == "success" && deployment.Build == "" {
				add(deployment.URL, "deployment")
			}
			add(homepage, "homepage")
		}
		pkg := manifests[service.Root]
		add(pkg.productionURL, "package")
		add(pkg.homepage, "package")
	}
	return result
}

func suggestedOrigin(raw, route string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 300 || strings.ContainsAny(raw, "?#%\\") {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Scheme != "https" || u.Host == "" || (u.Path != "" && u.Path != "/" && u.Path != route) {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	for _, blocked := range []string{"github.com", "githubusercontent.com", "vercel.com", "npmjs.com", "localhost", "test", "invalid"} {
		if host == blocked || strings.HasSuffix(host, "."+blocked) {
			return ""
		}
	}
	return origin("https://" + strings.TrimSuffix(strings.ToLower(u.Host), ":443"))
}
