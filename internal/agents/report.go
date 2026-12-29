package agents

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/shady-labs/cockblock-api/internal/apihttp"
	"github.com/shady-labs/cockblock-api/internal/features"
	"github.com/shady-labs/cockblock-api/internal/postgres"
)

func reportHash(r *http.Request) string {
	values := r.Header.Values("Authorization")
	if len(values) != 1 {
		return ""
	}
	key := reportKey.FindStringSubmatch(values[0])
	if key == nil {
		return ""
	}
	return hash(key[1])
}

func (s Server) report(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	key := reportHash(r)
	if key == "" {
		return invalidToken
	}
	body, e := features.Body(r)
	if e != nil {
		return e
	}
	build, err := agentBuild(r.Header.Values("Downbad-Agent"))
	if err != nil {
		return err
	}
	data, err := sample(body)
	if err != nil {
		return err
	}
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var history []object
		var workspace, server string
		// Use the same clock as CurrentReportIP even when the API host is ahead.
		var now int64
		err := tx.QueryRow(ctx, `SELECT workspace,id,history,(extract(epoch FROM clock_timestamp())*1000)::bigint
 FROM overline.servers WHERE token_hash=$1 FOR UPDATE`, key).Scan(&workspace, &server, &history, &now)
		if errors.Is(err, pgx.ErrNoRows) {
			return invalidToken
		}
		if err != nil {
			return err
		}
		if n := len(history); n > 0 {
			prev := history[n-1]
			stamp, _ := prev["time"].(float64)
			if now-int64(stamp) < 15000 {
				return &features.Error{Status: 429, Message: "Report too frequent."}
			}
			delete(prev, "interfaces")
			if services, ok := prev["services"].(object); ok {
				delete(services, "containers")
			}
			history = history[max(0, n-59):]
		}
		if err := postgres.RecordMetrics(ctx, tx, workspace, server, now, data); err != nil {
			return err
		}
		data["time"] = now
		if svc, ok := data["services"].(object); ok {
			if age, ok := svc["dockerAgeSeconds"].(int64); ok {
				svc["dockerObservedAt"] = now - age*1000
			}
			if svc["checksComplete"] == true {
				svc["checksObservedAt"] = now
			}
		}
		raw, err := json.Marshal(append(history, data))
		if err != nil {
			return err
		}
		buildJSON, err := json.Marshal(build)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE overline.servers SET history=$2::jsonb, agent_build=$3::jsonb,
 report_ip=NULLIF($4::text,'')::inet,report_ip_at=CASE WHEN $4::text<>'' THEN $5::bigint END
 WHERE token_hash=$1`, key, string(raw), string(buildJSON), reportIP(r), now)
		if err == nil && len(history) == 0 {
			return features.CompleteCoverage(ctx, tx, workspace, server)
		}
		return err
	})
	if err != nil {
		return err
	}
	w.Header().Set("Pninefive-Interfaces", "1")
	apihttp.JSON(w, 204, nil)
	return nil
}
