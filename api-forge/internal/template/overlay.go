package template

import (
	"fmt"
	"sort"
	"strings"
)

// FeatureSelection captures one feature's chosen variant (or absence).
type FeatureSelection struct {
	Name    string // e.g. "auth", "db", "ci", "docker"
	Variant string // empty for boolean features like docker; "" means inactive
}

// Active reports whether the feature was selected (variant set OR boolean on).
func (s FeatureSelection) Active() bool {
	return s.Variant != "" && s.Variant != "none" && s.Variant != "false"
}

// SelectionMap is the resolved set of feature selections, keyed by feature
// name. Boolean features store "true" as their variant.
type SelectionMap map[string]FeatureSelection

// Get returns the variant string for a feature, or "" if not selected.
func (s SelectionMap) Get(name string) string {
	if sel, ok := s[name]; ok {
		return sel.Variant
	}
	return ""
}

// ActiveFeatures returns the sorted names of all active features.
func (s SelectionMap) ActiveFeatures() []string {
	var out []string
	for name, sel := range s {
		if sel.Active() {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// ResolvedOverlay is one overlay directory that will be rendered on top of base.
type ResolvedOverlay struct {
	Feature string // docker / ci / db / auth ...
	Dir     string // directory under the stack, e.g. "auth-jwt"
}

// ResolveOverlays turns a SelectionMap into the deterministic ordered list of
// overlay directories. Order is alphabetical by feature name (the spec calls
// for deterministic ordering, and we pick alphabetically).
func (m *Manifest) ResolveOverlays(sel SelectionMap) ([]ResolvedOverlay, error) {
	var out []ResolvedOverlay
	for _, name := range sel.ActiveFeatures() {
		feat := m.Feature(name)
		if feat == nil {
			return nil, fmt.Errorf("feature %q is not declared by stack %q", name, m.Name)
		}
		variant := sel.Get(name)
		// boolean feature (no variants) → variant may be "true"
		if len(feat.Variants) == 0 {
			if variant != "" && variant != "true" {
				return nil, fmt.Errorf("feature %q does not accept variants (got %q)", name, variant)
			}
			out = append(out, ResolvedOverlay{Feature: name, Dir: feat.ResolveOverlay("")})
			continue
		}
		// variant feature: validate variant against declared list
		ok := false
		for _, v := range feat.Variants {
			if v == variant {
				ok = true
				break
			}
		}
		if !ok {
			return nil, fmt.Errorf("feature %q does not support variant %q (allowed: %s)", name, variant, strings.Join(feat.Variants, ", "))
		}
		out = append(out, ResolvedOverlay{Feature: name, Dir: feat.ResolveOverlay(variant)})
	}
	// already alphabetical because ActiveFeatures sorts
	return out, nil
}

// EvalValidation evaluates one validation rule against the selection. Returns
// (true, "") when the rule passes, (false, message) when it fails.
//
// Grammar supported (case-sensitive, single-quoted values):
//
//	"<lhs> == '<value>' -> <rhs> != ''"
//	"<lhs> == '<value>' -> <rhs> == '<value>'"
//
// Whitespace is significant only between tokens (multiple spaces collapse).
func EvalValidation(rule Validation, sel SelectionMap) (bool, string) {
	pre, req, ok := splitRule(rule.Expr)
	if !ok {
		// Malformed rule — fail closed
		return false, rule.Message
	}
	if !pre.eval(sel) {
		return true, ""
	}
	if req.eval(sel) {
		return true, ""
	}
	return false, rule.Message
}

// ruleClause is one side of a validation expression: `<var> <op> '<value>'`
type ruleClause struct {
	variable string
	op       string
	value    string
}

func (c ruleClause) eval(sel SelectionMap) bool {
	got := sel.Get(c.variable)
	switch c.op {
	case "==":
		return got == c.value
	case "!=":
		return got != c.value
	}
	return false
}

// splitRule parses "A -> B" where A and B are each `<var> <op> '<value>'`.
func splitRule(expr string) (pre, req ruleClause, ok bool) {
	idx := strings.Index(expr, "->")
	if idx < 0 {
		return pre, req, false
	}
	pre, ok = parseClause(strings.TrimSpace(expr[:idx]))
	if !ok {
		return pre, req, false
	}
	req, ok = parseClause(strings.TrimSpace(expr[idx+2:]))
	return pre, req, ok
}

// parseClause parses `<var> <op> '<value>'` or `<var> != ”` (empty literal).
func parseClause(s string) (ruleClause, bool) {
	var c ruleClause
	// op search: == or !=
	opIdx := -1
	op := ""
	for i := 0; i+1 < len(s); i++ {
		if s[i] == '=' && s[i+1] == '=' {
			opIdx = i
			op = "=="
			break
		}
		if s[i] == '!' && s[i+1] == '=' {
			opIdx = i
			op = "!="
			break
		}
	}
	if opIdx < 0 {
		return c, false
	}
	c.variable = strings.TrimSpace(s[:opIdx])
	c.op = op
	rest := strings.TrimSpace(s[opIdx+2:])
	// Strip single quotes (allow '' as empty)
	if len(rest) >= 2 && rest[0] == '\'' && rest[len(rest)-1] == '\'' {
		c.value = rest[1 : len(rest)-1]
	} else {
		c.value = rest
	}
	if c.variable == "" {
		return c, false
	}
	return c, true
}
