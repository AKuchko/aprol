// Package openapi embeds the shared APROL API specification.
package openapi

import "embed"

//go:embed openapi.json
var Files embed.FS
