// Package brand keeps public links separate from the historical passkey RP.
package brand

const (
	Public = "https://pninefive.xyz"
	Pilot  = "https://overline-pilot.vercel.app"
)

// Never change the origin of local or independently configured installations.
func PublicLink(origin string) string {
	if origin == Pilot {
		return Public
	}
	return origin
}
