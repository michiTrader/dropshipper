// Package webassets shares the original Motor's static visual assets.
package webassets

import "embed"

// FS excludes Go sources and contains only the original public static files.
//
//go:embed *.html *.js *.css *.png *.svg *.webmanifest fonts/*
var FS embed.FS
