// Package envforge holds the assets embedded into the envforge binary.
// The CLI lives in cmd/envforge and the implementation in internal/.
// See docs/adr/0018-embed-assets-in-single-binary.md.
package envforge

import "embed"

// Catalog contains the built-in service templates (catalog/<service>/...).
//
//go:embed catalog
var Catalog embed.FS

// Blueprints contains the built-in environment templates.
//
//go:embed blueprints
var Blueprints embed.FS

// Platform contains the configuration of the long-lived platform stack.
//
//go:embed platform
var Platform embed.FS

// Schema contains the JSON Schema of envforge.yaml.
//
//go:embed schema
var Schema embed.FS
