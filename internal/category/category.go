package category

import "strings"

var defaults = map[string]struct{}{
	"food":          {},
	"shopping":      {},
	"medical":       {},
	"transport":     {},
	"entertainment": {},
	"utilities":     {},
	"rent":          {},
	"income":        {},
	"investment":    {},
	"other":         {},
}

func Normalize(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func Valid(s string) bool {
	_, ok := defaults[Normalize(s)]
	return ok
}

func All() []string {
	out := make([]string, 0, len(defaults))
	for k := range defaults {
		out = append(out, k)
	}
	return out
}
