package identity

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/shady-labs/cockblock-api/internal/apihttp"
)

const (
	organizationsPath = "/app/api/organizations"
	// Workspaces a person may own. Joining someone else's by invitation does
	// not count, so everyone can still be invited anywhere.
	ownedOrganizations = 5
	// Projects in one workspace. Each project carries its own plan limits, so
	// the cap also bounds what one workspace can add.
	organizationProjects = 10
)

// One name field from a small JSON body: 1–60 characters, no control codes.
func readName(r *http.Request, field, missingName string) (string, error) {
	data, err := requestBody(r, 1024)
	if err != nil {
		return "", err
	}
	var input map[string]string
	decoder := json.NewDecoder(bytes.NewReader(data))
	if decoder.Decode(&input) != nil || len(input) != 1 {
		return "", fail(400, missingName)
	}
	name := strings.TrimSpace(input[field])
	if name == "" || utf8.RuneCountInString(name) > 60 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", fail(400, missingName)
	}
	return name, nil
}

func newProjectSlug() string {
	var b [8]byte
	rand.Read(b[:])
	return "team-" + hex.EncodeToString(b[:])
}

// Create or rename projects in the current project's organization, or rename
// the organization. Owners and admins manage projects; only owners rename the
// organization. A new project opens for every owner and admin at once; members
// get it only when someone adds it to their list.
func (h *handler) organizationProjects(w http.ResponseWriter, r *http.Request, path, slug, user string) error {
	ctx := r.Context()
	var rename, renameOrg string
	switch rest := strings.TrimPrefix(path, organizationPath); {
	case rest == "" && r.Method == "PATCH":
		renameOrg = "organization"
	case rest == "/projects" && r.Method == "POST":
	case strings.HasPrefix(rest, "/projects/") && r.Method == "PATCH" && workspaceSlug.MatchString(rest[len("/projects/"):]):
		rename = rest[len("/projects/"):]
	default:
		return missing
	}
	label := "Name the project in 60 characters or fewer."
	if renameOrg != "" {
		label = "Name the workspace in 60 characters or fewer."
	}
	name, err := readName(r, "name", label)
	if err != nil {
		return err
	}
	status := 200
	var body object
	err = pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		org, role, err := organizationRole(ctx, tx, slug, user, true)
		if err != nil {
			return err
		}
		now := time.Now().UnixMilli()
		switch {
		case renameOrg != "":
			if role != "owner" {
				return fail(403, "Only owners rename the workspace.")
			}
			var before string
			if err = tx.QueryRow(ctx, `SELECT name FROM overline.organizations WHERE slug=$1`, org).Scan(&before); err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, `UPDATE overline.organizations SET name=$2 WHERE slug=$1`, org, name); err != nil {
				return err
			}
			body = object{"slug": org, "name": name}
			return recordOrganization(ctx, tx, org, user, "rename", org, before+" → "+name, now)
		case role != "owner" && role != "admin":
			return fail(403, "Only owners and admins manage projects.")
		case rename != "":
			var before string
			err = tx.QueryRow(ctx, `SELECT name FROM overline.workspaces WHERE slug=$1 AND organization=$2 FOR UPDATE`, rename, org).Scan(&before)
			if errors.Is(err, pgx.ErrNoRows) {
				return missing
			}
			if err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, `UPDATE overline.workspaces SET name=$2 WHERE slug=$1`, rename, name); err != nil {
				return err
			}
			body = object{"slug": rename, "name": name}
			return recordOrganization(ctx, tx, org, user, "project", rename, "renamed "+before+" to "+name, now)
		}
		var count int
		if err = tx.QueryRow(ctx, `SELECT count(*) FROM overline.workspaces WHERE organization=$1`, org).Scan(&count); err != nil {
			return err
		}
		if count >= organizationProjects {
			return fail(409, "This workspace has the most projects it can hold.")
		}
		project := newProjectSlug()
		// The new project keeps the plan of the project it was created from.
		if _, err = tx.Exec(ctx, `INSERT INTO overline.workspaces(slug,token_hash,name,created,organization,self_serve,
  monitor_limit,hook_limit,server_limit,agent_signup,webhook_signup)
  SELECT $1,$2,$3,$4,organization,self_serve,monitor_limit,hook_limit,server_limit,agent_signup,webhook_signup
  FROM overline.workspaces WHERE slug=$5`, project, digest(opaque()), name, now, slug); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO overline.app_members(user_id,workspace,joined)
  SELECT user_id,$2,$3 FROM overline.organization_members WHERE organization=$1 AND role IN ('owner','admin')`, org, project, now); err != nil {
			return err
		}
		status, body = 201, object{"slug": project, "name": name}
		return recordOrganization(ctx, tx, org, user, "project", project, "created "+name, now)
	})
	if err != nil {
		return err
	}
	apihttp.DashboardJSON(w, status, body)
	return nil
}

// A new workspace with its first project, owned by the caller. The caller
// keeps every other membership; the dashboard switches to the project.
func (h *handler) createOrganization(w http.ResponseWriter, r *http.Request, user string) error {
	if r.Method != "POST" {
		return missing
	}
	name, err := readName(r, "name", "Name the workspace in 60 characters or fewer.")
	if err != nil {
		return err
	}
	ctx := r.Context()
	var body object
	err = pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		// Lock the account so two requests can't both pass the limit.
		var owned int
		err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM overline.organization_members m WHERE m.user_id=u.id AND m.role='owner')
  FROM overline.app_users u WHERE u.id=$1 AND NOT u.suspended FOR UPDATE OF u`, user).Scan(&owned)
		if errors.Is(err, pgx.ErrNoRows) {
			return signedOut
		}
		if err != nil {
			return err
		}
		if owned >= ownedOrganizations {
			return fail(409, "You already own 5 workspaces. Leave or hand one over to create another.")
		}
		project, now := newProjectSlug(), time.Now().UnixMilli()
		// The database makes the workspace (organization) for a project that
		// names none, and the first person in it its owner.
		if _, err = tx.Exec(ctx, `INSERT INTO overline.workspaces(slug,token_hash,name,created,self_serve)
  VALUES($1,$2,'Default',$3,true)`, project, digest(opaque()), now); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE overline.organizations SET name=$2 WHERE slug=$1`, project, name); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO overline.app_members(user_id,workspace,joined) VALUES($1,$2,$3)`, user, project, now); err != nil {
			return err
		}
		body = object{"organization": object{"slug": project, "name": name, "role": "owner"},
			"project": object{"slug": project, "name": "Default"}}
		return nil
	})
	if err != nil {
		return err
	}
	apihttp.DashboardJSON(w, 201, body)
	return nil
}

// Writes from a dashboard tab name the project it was opened in, and a bearer
// token never manages workspaces.
func sessionWrite(r *http.Request, slug string) error {
	if len(r.Header.Values("Authorization")) > 0 {
		return signedOut
	}
	if expected := r.Header.Values("X-Downbad-Workspace"); len(expected) != 1 || expected[0] != slug {
		return fail(403, "Reload the workspace before changing it.")
	}
	return nil
}
