// Package plugins carries the built-in plugins: their manifests and scripts.
package plugins

import "embed"

//go:embed */manifest.json */*.py
var Files embed.FS
