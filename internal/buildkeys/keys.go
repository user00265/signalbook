// Package buildkeys holds all application-level API keys baked into the binary
// at build time via -ldflags -X.
//
// Keys in this file belong to the Signal Book application, never to individual
// users. They are intentionally left blank in source and injected by CI release
// builds from environment secrets:
//
//	go build -ldflags "\
//	  -X github.com/user00265/signalbook/internal/buildkeys.ClubLogAPIKey=$CLUBLOG_API_KEY \
//	  -X github.com/user00265/signalbook/internal/buildkeys.HamDashAPIKey=$HAMDASH_API_KEY" \
//	  ./cmd/signalbook
//
// When a key is blank and no runtime config override is provided, subsystems
// that depend on it gracefully disable themselves or fall back to keyless
// sources.
package buildkeys

import "strings"

var (
	// ClubLogAPIKey is the application API key registered with ClubLog for
	// cty.xml downloads and QSO uploads.
	ClubLogAPIKey string

	// HamDashAPIKey is the application API key for HamDash live contest scoring.
	HamDashAPIKey string

	// DxQSOVendorToken is the application vendor bearer token for DxQSO uploads.
	DxQSOVendorToken string
)

// Resolve returns override when non-blank, otherwise baked. Both values are
// trimmed of surrounding whitespace.
func Resolve(override, baked string) string {
	if v := strings.TrimSpace(override); v != "" {
		return v
	}
	return strings.TrimSpace(baked)
}
