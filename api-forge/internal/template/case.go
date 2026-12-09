package template

import (
	"strings"
	"unicode"
)

// toKebab lowercases the input and inserts '-' between word boundaries.
//
//	MyAPI -> my-api
//	my_api -> my-api
//	MyAPIName -> my-api-name
//	fooBar -> foo-bar
func toKebab(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	runes := []rune(s)
	var b strings.Builder
	b.Grow(len(runes) + 4)
	for i, r := range runes {
		isUpper := unicode.IsUpper(r)
		isLower := unicode.IsLower(r)
		isDigit := unicode.IsDigit(r)
		switch {
		case r == '_' || r == ' ' || r == '-':
			if i > 0 && (b.Len() == 0 || b.String()[b.Len()-1] != '-') {
				b.WriteByte('-')
			}
		case isUpper:
			// Insert '-' before this uppercase if either:
			//   (a) previous char was lowercase or digit ("fooBar" -> "foo-bar"), OR
			//   (b) previous was uppercase AND next is lowercase ("APIName" -> "api-name").
			prevLower := i > 0 && (unicode.IsLower(runes[i-1]) || unicode.IsDigit(runes[i-1]))
			prevUpperNextLower := i > 0 && i+1 < len(runes) &&
				unicode.IsUpper(runes[i-1]) && unicode.IsLower(runes[i+1])
			if (prevLower || prevUpperNextLower) && b.Len() > 0 && b.String()[b.Len()-1] != '-' {
				b.WriteByte('-')
			}
			b.WriteRune(unicode.ToLower(r))
		case isLower, isDigit:
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	out := b.String()
	// Collapse repeated dashes
	for strings.Contains(out, "--") {
		out = strings.ReplaceAll(out, "--", "-")
	}
	return strings.Trim(out, "-")
}

// toSnake produces snake_case (same as kebab but with '_').
func toSnake(s string) string {
	return strings.ReplaceAll(toKebab(s), "-", "_")
}

// toPascal produces PascalCase.
//
//	my-api -> MyApi
//	my_api Foo -> MyApiFoo
func toPascal(s string) string {
	kebab := toKebab(s)
	if kebab == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(kebab))
	capitalize := true
	for _, r := range kebab {
		if r == '-' || r == '_' {
			capitalize = true
			continue
		}
		if capitalize {
			b.WriteRune(unicode.ToUpper(r))
			capitalize = false
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// toCamel produces camelCase (lower-camel).
func toCamel(s string) string {
	p := toPascal(s)
	if p == "" {
		return p
	}
	r := []rune(p)
	r[0] = unicode.ToLower(r[0])
	return string(r)
}
