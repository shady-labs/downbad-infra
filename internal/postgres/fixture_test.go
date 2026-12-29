package postgres

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func openTestStore(t *testing.T) (context.Context, *Store) {
	t.Helper()
	connection := os.Getenv("OVERLINE_GO_TEST_DATABASE_URL")
	if connection == "" {
		t.Skip("set OVERLINE_GO_TEST_DATABASE_URL to a disposable local migrated database")
	}
	location, err := url.Parse(connection)
	if err != nil || (location.Hostname() != "127.0.0.1" && location.Hostname() != "localhost" && location.Hostname() != "::1") || !strings.HasPrefix(location.Path, "/cockblock_go_test") {
		t.Fatal("expected a disposable loopback database")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	t.Cleanup(cancel)
	store, err := Open(ctx, connection, os.Getenv("OVERLINE_DATABASE_CA"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	return ctx, store
}
