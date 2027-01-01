package monitorapi

import "os"

// Delhi is a diagnostic source with independent scheduling and permissions.
const DelhiRegion = "del1"
const DelhiInterval = 1800

func DelhiDispatchEnabled() bool {
	return os.Getenv("P95_COMMUNITY_CUSTOMER_BETA") == "1" && os.Getenv("VERCEL_ENV") != "preview"
}
