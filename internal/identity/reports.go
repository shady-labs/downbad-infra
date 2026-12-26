package identity

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"

	"github.com/jackc/pgx/v5"
)

var reportPattern = regexp.MustCompile("^/admin/reports(?:/([a-z0-9-]{1,64})(?:/images/([a-z0-9-]{1,64}))?)?$")

// The caller verifies the current platform session in this transaction.
// List metadata without fetching document bodies or screenshot bytes.
func (a administrator) report(ctx context.Context, tx pgx.Tx, slug, asset string) (object, []byte, error) {
	if slug == "" {
		rows, err := tx.Query(ctx, `SELECT slug, title, summary, category, to_char(report_date,'YYYY-MM-DD') AS date
  FROM overline.admin_reports WHERE published ORDER BY report_date DESC, slug`)
		if err != nil {
			return nil, nil, err
		}
		items, err := pgx.CollectRows(rows, pgx.RowToMap)
		return object{"items": items}, nil, err
	}
	if asset != "" {
		var data []byte
		err := tx.QueryRow(ctx, `SELECT i.content FROM overline.admin_report_images i
   JOIN overline.admin_reports r ON r.slug=i.report
   WHERE r.published AND i.report=$1 AND i.asset=$2`, slug, asset).Scan(&data)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, missing
		}
		return nil, data, err
	}
	var doc json.RawMessage
	var title string
	err := tx.QueryRow(ctx, "SELECT title,document FROM overline.admin_reports WHERE published AND slug=$1", slug).Scan(&title, &doc)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, missing
	}
	if err != nil {
		return nil, nil, err
	}
	return object{"title": title, "document": doc}, nil, a.audit(ctx, tx, "read report", slug, "")
}

func writeReportImage(w http.ResponseWriter, r *http.Request, data []byte) error {
	mime := http.DetectContentType(data)
	if mime != "image/png" && mime != "image/jpeg" {
		return missing
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
	return nil
}
