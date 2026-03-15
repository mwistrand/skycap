package config

import "testing"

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
