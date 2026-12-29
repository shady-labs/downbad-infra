package service

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func checkSecurityNotifications(t *testing.T, request assistantRequest, seed func(string, ...any), workspace, foreign, session, other, visit, legacy string) {
	t.Helper()
	const endpoint = "/app/api/security-notifications"
	const origin = "http://localhost:3000"
	id := uuid.NewString()
	seed("INSERT INTO overline.subscriptions(workspace,id,name,url,event,created) VALUES($1,$2,'security','https://example.invalid/private','both',0)", workspace, id)
	defer seed("DELETE FROM overline.subscriptions WHERE workspace=$1 AND id=$2", workspace, id)
	body := fmt.Sprintf(`{"subscriptionId":%q,"environment":"prod","minimumSeverity":"high"}`, id)
	request("GET", endpoint, session, "", "", origin, 403)
	request("GET", endpoint, session, legacy, "", origin, 403, workspace)
	request("GET", "/admin/workspace/"+visit+"/api/security-notifications", other, "", "", origin, 404)
	request("GET", "/v1/security-notifications", "", legacy, "", "", 404)
	request("POST", endpoint, session, "", body, origin, 403, foreign)
	request("POST", endpoint, other, "", body, origin, 404, foreign)
	for _, bad := range []string{strings.Replace(body, "high", "urgent", 1), strings.Replace(body, "prod", "*", 1), strings.Replace(body, "}", `,"url":"https://example.invalid/unauthorized"}`, 1)} {
		request("POST", endpoint, session, "", bad, origin, 400, workspace)
	}
	request("POST", endpoint, session, "", body, origin, 201, workspace)
	request("POST", endpoint, session, "", body, origin, 409, workspace)
	list := request("GET", endpoint, session, "", "", origin, 200, workspace)
	if !strings.Contains(list, id) || strings.Contains(list, "private") {
		t.Fatal("unexpected route details")
	}
	if strings.Contains(request("GET", endpoint, other, "", "", origin, 200, foreign), id) {
		t.Fatal("cross-workspace route")
	}
	path := endpoint + "?subscriptionId=" + id
	request("DELETE", path+"&subscriptionId="+id, session, "", "", origin, 400, workspace)
	request("DELETE", path, other, "", "", origin, 404, foreign)
	request("DELETE", path, session, "", "", origin, 204, workspace)
	if strings.Contains(request("GET", endpoint, session, "", "", origin, 200, workspace), id) {
		t.Fatal("route not removed")
	}
}
