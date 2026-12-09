// Package templates exposes the embedded template tree consumed by api-forge.
//
// The whole stacks/ subtree is compiled into the binary via //go:embed so the
// resulting CLI never needs network access at runtime.
package templates

import "embed"

// FS holds the embedded template tree. Consumers must treat it as read-only.
//
//go:embed all:stacks
var FS embed.FS

// Root is the virtual directory inside [FS] where the per-stack template
// directories live.
const Root = "stacks"
