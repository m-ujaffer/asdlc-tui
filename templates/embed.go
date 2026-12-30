// Package templates holds the built-in layers.
package templates

import "embed"

// FS is the layer tree. The all: prefix keeps dotfiles.
//
//go:embed all:layers
var FS embed.FS
