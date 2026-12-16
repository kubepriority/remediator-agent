package remediator

import (
	_ "embed"
	"strings"
)

//go:embed VERSION
var release string

func Version() string { return strings.TrimSpace(release) }
