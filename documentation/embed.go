// Package docs embeds operator-facing documentation served by the web router.
package docs

import _ "embed"

// ReverseProxyDoc holds the reverse-proxy setup guide served at /documentation/reverse-proxy.md.
//
//go:embed reverse-proxy.md
var ReverseProxyDoc []byte
