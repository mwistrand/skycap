package config

import (
	"strings"
	"testing"
)

func TestSlugify(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"My Product", "my-product"},
		{"hello world", "hello-world"},
		{"UPPER CASE", "upper-case"},
		{"special!@#chars", "specialchars"},
		{"multiple   spaces", "multiple-spaces"},
		{"---leading-trailing---", "leading-trailing"},
		{"foo--bar", "foo-bar"},
		{"a - b - c", "a-b-c"},
		{"../etc/passwd", "etcpasswd"},
		{"hello/world", "helloworld"},
		{"", ""},
		{"123", "123"},
		{"a", "a"},
		{"-", ""},
	}

	for _, tt := range tests {
		got := Slugify(tt.input)
		if got != tt.want {
			t.Errorf("Slugify(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

// TestSlugify_LengthCap verifies an oversized name does not produce an
// oversized slug (and thus an oversized filename).
func TestSlugify_LengthCap(t *testing.T) {
	huge := strings.Repeat("a", 10000)
	got := Slugify(huge)
	if len(got) > maxSlugLength {
		t.Errorf("Slugify produced %d-char slug, exceeds cap %d", len(got), maxSlugLength)
	}
	// And remains non-empty when the input has at least one usable rune.
	if got == "" {
		t.Errorf("Slugify produced empty slug for non-empty input")
	}
}
