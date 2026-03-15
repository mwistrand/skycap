package config

import "strings"

// Slugify converts a name to a filesystem-safe, URL-safe slug.
// It lowercases, replaces spaces with hyphens, strips non-alphanumeric
// characters (except hyphens), collapses consecutive hyphens, and trims
// leading/trailing hyphens.
func Slugify(name string) string {
	s := strings.ToLower(name)
	s = strings.ReplaceAll(s, " ", "-")
	var result strings.Builder
	prevHyphen := false
	for _, c := range s {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			result.WriteRune(c)
			prevHyphen = false
		} else if c == '-' && !prevHyphen {
			result.WriteRune(c)
			prevHyphen = true
		}
	}
	return strings.Trim(result.String(), "-")
}
