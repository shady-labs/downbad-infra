// Package widgets serves the dashboard routes that manage embeddable system
// stats widgets. Routing and the signed-in workspace check happen before this
// package; storage lives in internal/postgres.
package widgets

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shady-labs/cockblock-api/internal/apihttp"
	"github.com/shady-labs/cockblock-api/internal/features"
	"github.com/shady-labs/cockblock-api/internal/postgres"
	"github.com/shady-labs/cockblock-api/internal/publicapi"
)

const (
	nameMax    = 40
	originsMax = 10
)

var (
	missing = &features.Error{Status: 404, Message: "Resource not found."}
	stale   = &features.Error{Status: 409, Message: "This widget changed. Reload before saving."}
	limit   = &features.Error{Status: 400, Message: fmt.Sprintf("This workspace has reached %d widgets.", postgres.WidgetLimit)}

	metricNames = []string{"cpu", "memory", "disk", "network"}
	rangeNames  = []string{"1h", "24h", "7d"}
	// Lowercase https host with an optional port and nothing after it.
	secureOrigin = regexp.MustCompile(`^https://([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*(:[1-9][0-9]{0,4})?$`)
	// Loopback for testing an embed locally. The port is required.
	localOrigin = regexp.MustCompile(`^http://(localhost|127\.0\.0\.1):([1-9][0-9]{0,4})$`)
	portSuffix  = regexp.MustCompile(`:([0-9]+)$`)
)

// Serve handles /app/api/widgets and /app/api/widgets/{id} for one workspace.
func Serve(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool, slug, suffix string) {
	err := route(w, r, pool, slug, suffix)
	if err == nil {
		return
	}
	var problem *features.Error
	if !errors.As(err, &problem) {
		problem = &features.Error{Status: 500, Message: "Unexpected service error."}
	}
	apihttp.JSON(w, problem.Status, map[string]string{"error": problem.Message})
}

func route(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool, slug, suffix string) error {
	ctx := r.Context()
	if suffix == "widgets" {
		switch r.Method {
		case http.MethodGet:
			items, err := postgres.ListWidgets(ctx, pool, slug)
			if err != nil {
				return err
			}
			apihttp.JSON(w, 200, map[string]any{"items": items})
			return nil
		case http.MethodPost:
			body, e := features.Body(r)
			if e != nil {
				return e
			}
			id, ok := body["serverId"].(string)
			if !ok || id == "" || len(id) > 64 {
				return bad("serverId must be the ID of a server in this workspace.")
			}
			in, e := fields(body)
			if e != nil {
				return e
			}
			in.ServerID = id
			specs, e := specsField(body)
			if e != nil {
				return e
			}
			in.Specs = specs != nil && *specs
			out, err := postgres.CreateWidget(ctx, pool, slug, in)
			if err != nil {
				return storage(err)
			}
			apihttp.JSON(w, 201, out)
			return nil
		}
		return missing
	}
	id, ok := cutID(suffix)
	if !ok || !publicapi.WidgetID.MatchString(id) {
		return missing
	}
	switch r.Method {
	case http.MethodPatch:
		body, e := features.Body(r)
		if e != nil {
			return e
		}
		version, ok := body["version"].(string)
		if !ok || version == "" || len(version) > 64 {
			return bad("version must be the version you loaded.")
		}
		in, e := fields(body)
		if e != nil {
			return e
		}
		specs, e := specsField(body)
		if e != nil {
			return e
		}
		out, err := postgres.UpdateWidget(ctx, pool, slug, id, version, in, specs)
		if err != nil {
			return storage(err)
		}
		apihttp.JSON(w, 200, out)
		return nil
	case http.MethodDelete:
		if err := postgres.DeleteWidget(ctx, pool, slug, id); err != nil {
			return storage(err)
		}
		apihttp.JSON(w, 204, nil)
		return nil
	}
	return missing
}

func cutID(suffix string) (string, bool) {
	const prefix = "widgets/"
	if len(suffix) <= len(prefix) || suffix[:len(prefix)] != prefix {
		return "", false
	}
	return suffix[len(prefix):], true
}

func storage(err error) error {
	switch {
	case errors.Is(err, postgres.ErrWidgetMissing):
		return missing
	case errors.Is(err, postgres.ErrWidgetStale):
		return stale
	case errors.Is(err, postgres.ErrWidgetLimit):
		return limit
	}
	return err
}

func bad(message string) *features.Error { return &features.Error{Status: 400, Message: message} }

// fields validates the editable part of a widget. serverId is fixed after
// creation and other properties are ignored.
func fields(body map[string]any) (postgres.Widget, *features.Error) {
	var out postgres.Widget
	name, e := features.Text(body["name"], "name", nameMax, false)
	if e != nil {
		return out, e
	}
	out.Name = name
	if out.Metrics, e = metrics(body["metrics"]); e != nil {
		return out, e
	}
	span, ok := body["range"].(string)
	if !ok || !slices.Contains(rangeNames, span) {
		return out, bad("range must be 1h, 24h or 7d.")
	}
	out.Range = span
	if out.AnySite, ok = body["anySite"].(bool); !ok {
		return out, bad("anySite must be true or false.")
	}
	if out.Origins, e = origins(body["origins"]); e != nil {
		return out, e
	}
	if out.Enabled, ok = body["enabled"].(bool); !ok {
		return out, bad("enabled must be true or false.")
	}
	return out, nil
}

// specsField returns nil when specs is absent, so PATCH keeps the stored value.
func specsField(body map[string]any) (*bool, *features.Error) {
	value, present := body["specs"]
	if !present {
		return nil, nil
	}
	specs, ok := value.(bool)
	if !ok {
		return nil, bad("specs must be true or false.")
	}
	return &specs, nil
}

func metrics(value any) ([]string, *features.Error) {
	const message = "metrics must list 1 to 4 of cpu, memory, disk and network, each once."
	list, ok := value.([]any)
	if !ok || len(list) == 0 || len(list) > len(metricNames) {
		return nil, bad(message)
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		name, ok := item.(string)
		if !ok || !slices.Contains(metricNames, name) || slices.Contains(out, name) {
			return nil, bad(message)
		}
		out = append(out, name)
	}
	return out, nil
}

func origins(value any) ([]string, *features.Error) {
	list, ok := value.([]any)
	if !ok || len(list) > originsMax {
		return nil, bad(fmt.Sprintf("origins must list up to %d sites.", originsMax))
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		origin, ok := item.(string)
		if !ok || !validOrigin(origin) {
			return nil, bad("Each origin must be https://host or https://host:port in lowercase with no path, or http://localhost:port or http://127.0.0.1:port.")
		}
		out = append(out, origin)
	}
	return out, nil
}

func validOrigin(origin string) bool {
	if len(origin) > 270 || !secureOrigin.MatchString(origin) && !localOrigin.MatchString(origin) {
		return false
	}
	if port := portSuffix.FindStringSubmatch(origin); port != nil {
		n, err := strconv.Atoi(port[1])
		return err == nil && n >= 1 && n <= 65535
	}
	return true
}
