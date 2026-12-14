// Package web embeds HTML templates and static PWA assets into the Go binary.
package web

import "embed"

//go:embed templates/*.html static/* static/icons/*
var Assets embed.FS
