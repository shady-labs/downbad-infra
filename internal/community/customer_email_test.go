package community

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestCustomerReviewAdminEmail(t *testing.T) {
	t.Setenv("VERCEL_ENV", "")
	t.Setenv("BREVO_API_KEY", "fixture")
	t.Setenv("BREVO_SENDER_EMAIL", "sender@example.invalid")
	t.Setenv("OVERLINE_APP_ORIGIN", Origin)
	t.Setenv("P95_COMMUNITY_CUSTOMER_BETA", "")
	f := setup(t)
	f.enroll(t, true)
	workspace := f.customerWorkspace(t)
	const target = "https://example.com/health"
	f.lookupTXT = func(context.Context, string) ([]string, error) {
		return []string{customerProof(workspace, target)}, nil
	}
	f.customerAdmin(t, "admit-customer-project", workspace, target, nil)
	admin := func(action, address string, want error) map[string]any {
		t.Helper()
		var result map[string]any
		err := pgx.BeginFunc(t.Context(), f.pool, func(tx pgx.Tx) error {
			host, err := lockSlot(t.Context(), tx)
			if err != nil {
				return err
			}
			raw, err := json.Marshal(adminCommand{Action: action, Revision: host.revision, Confirmed: true, Recipient: address})
			if err != nil {
				return err
			}
			result, _, err = f.Admin(t.Context(), tx, raw)
			return err
		})
		if !errors.Is(err, want) {
			t.Fatalf("action %s returned %v, want %v", action, err, want)
		}
		return result
	}
	const address = "host@example.invalid"
	admin("offer-customer-scope", "Display <host@example.invalid>", ErrInput)
	f.customerAdmin(t, "offer-customer-scope", "", "", nil)
	state := admin("email-customer-scope", address, nil)
	scope, ok := state["customerScope"].(*customerScope)
	encoded, _ := json.Marshal(state)
	if !ok || scope.State != "pending" || state["customerReviewEmail"] != "queued" ||
		state["customerDispatchOpen"] != false || strings.Contains(string(encoded), address) {
		t.Fatal("existing offer must stay pending with a private, queued email")
	}
	admin("email-customer-scope", address, ErrTransition)
	admin("disable-customer-scope", "", nil)
	admin("email-customer-scope", address, ErrTransition)
	state = admin("offer-customer-scope", address, nil)
	next, ok := state["customerScope"].(*customerScope)
	if !ok || next.State != "pending" || next.Revision == scope.Revision || state["customerReviewEmail"] != "queued" {
		t.Fatal("confirm must create the offer and queue its notification")
	}
}
