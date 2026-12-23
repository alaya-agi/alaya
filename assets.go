// Package assets embeds portable files that must survive a binary install.
package assets

import "embed"

// FS contains the portable ALAYA Agent Skill.
//
//go:embed all:skills/alaya
var FS embed.FS
