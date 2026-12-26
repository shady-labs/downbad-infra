package service

import (
	"strings"
	"testing"
)

func checkReports(t *testing.T, req assistantRequest, exec func(string, ...any), actor, admin, member, visit, token string, now int64) {
	t.Helper()
	const root = "/admin/reports"
	const origin = "http://localhost:3000"
	path := root + "/" + actor
	image := path + "/images/one"
	exec(`INSERT INTO overline.admin_reports(slug,title,category,report_date,summary,document,published)
 VALUES ($1,'Test','UX',current_date,'Example','{"sections":[{"title":"Private finding"}]}',true),
 ($1||'-draft','Hidden','UX',current_date,'Draft','{"sections":[]}',false)`, actor)
	defer exec("DELETE FROM overline.admin_reports WHERE slug IN ($1,$1||'-draft')", actor)
	exec(`INSERT INTO overline.admin_report_images VALUES ($1,'one',decode('89504e470d0a1a0a','hex')),($1,'invalid','plain'),($1||'-draft','one','draft')`, actor)
	for _, url := range []string{root, path, image} {
		req("GET", url, "", "", "", origin, 401)
		req("GET", url, "", token, "", origin, 401)
		req("GET", url, member, "", "", origin, 403)
		req("POST", url, admin, "", "{}", origin, 404)
	}
	list := req("GET", root, admin, "", "", origin, 200)
	if !strings.Contains(list, actor) || strings.Contains(list, "Private finding") || strings.Contains(list, actor+"-draft") {
		t.Fatal("report index scope")
	}
	if !strings.Contains(req("GET", path, admin, "", "", origin, 200), "Private finding") {
		t.Fatal("missing report")
	}
	if !strings.HasPrefix(req("GET", image, admin, "", "", origin, 200), "\x89PNG") {
		t.Fatal("missing capture")
	}
	for _, url := range []string{path + "-draft", path + "-draft/images/one", path + "/images/invalid", path + "/images/other", path + "/images/%2e%2e", "/admin/workspace/" + visit + "/api/reports"} {
		req("GET", url, admin, "", "", origin, 404)
	}
	exec("UPDATE overline.platform_admins SET granted=$2 WHERE user_id=$1", actor, now+60000)
	req("GET", image, admin, "", "", origin, 401)
	exec("UPDATE overline.platform_admins SET granted=$2 WHERE user_id=$1", actor, now-1000)
}
