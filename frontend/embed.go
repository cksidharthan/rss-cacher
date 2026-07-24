package frontend

import "embed"

// FS holds the static files produced by `pnpm build` inside this directory.
// The Nuxt static preset outputs to frontend/dist/ (configured in nuxt.config.ts).
//
//go:embed all:dist
var FS embed.FS
