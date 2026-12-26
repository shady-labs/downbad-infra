package agents

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shady-labs/cockblock-api/internal/apihttp"
	"github.com/shady-labs/cockblock-api/internal/network"
	"github.com/shady-labs/cockblock-api/internal/postgres"
)

// An authenticated reporter can influence its network exit. Treat even a valid
// address as an editable suggestion, never proof of ownership or reachability.
func reportIP(r *http.Request) string {
	if os.Getenv("VERCEL") != "1" {
		return ""
	}
	// The Express hop replaces this field using its own edge observation. Never
	// fall back to the proxy's outgoing IP if the observation was unavailable.
	key := "X-Vercel-Forwarded-For"
	if r.UserAgent() == "downbad-report-gateway" || r.Header.Get("Downbad-Report-IP") != "" {
		if !validRelay(r, time.Now().Unix()) {
			return ""
		}
		key = "Downbad-Report-IP"
	} else if r.UserAgent() == "node" || r.UserAgent() == "undici" {
		return ""
	}
	values := r.Header.Values(key)
	if len(values) != 1 {
		return ""
	}
	return network.PublicIP(values[0])
}

// Bind the gateway's observation to this agent credential and a short validity
// window. This authenticates only a suggestion, never an agent or monitor write.
func validRelay(r *http.Request, now int64) bool {
	key := os.Getenv("DOWNBAD_REPORT_RELAY_KEY")
	if len(key) < 32 {
		return false
	}
	for _, k := range []string{"Downbad-Report-IP", "Downbad-Report-Time", "Downbad-Report-Signature", "Authorization"} {
		if len(r.Header.Values(k)) != 1 {
			return false
		}
	}
	ts := r.Header.Get("Downbad-Report-Time")
	stamp, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || stamp < now-60 || stamp > now+10 {
		return false
	}
	sig, err := hex.DecodeString(r.Header.Get("Downbad-Report-Signature"))
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte("downbad.report.v1\n" + ts + "\n" + r.Header.Get("Downbad-Report-IP") + "\n" + r.Header.Get("Authorization")))
	return hmac.Equal(sig, mac.Sum(nil))
}

func (s Server) uptimeHint(w http.ResponseWriter, r *http.Request, slug, id string) error {
	var ip string
	err := s.Pool.QueryRow(r.Context(), "SELECT "+postgres.CurrentReportIP+" FROM overline.servers WHERE workspace=$1 AND id=$2", slug, id).Scan(&ip)
	if errors.Is(err, pgx.ErrNoRows) {
		return missing
	}
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "private, no-store")
	apihttp.JSON(w, 200, object{"suggestedIP": network.PublicIP(ip)})
	return nil
}
