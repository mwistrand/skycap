package cmd

import "testing"

func TestToSlug(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"Skycap", "skycap"},
		{"My Cool App", "my-cool-app"},
		{"hello_world!", "helloworld"},
		{"  spaces  ", "spaces"},
		{"Multi---Dash", "multi-dash"},
		{"UPPERCASE", "uppercase"},
		{"with.dots.and@symbols", "withdotsandsymbols"},
	}

	for _, tt := range tests {
		got := toSlug(tt.input)
		if got != tt.want {
			t.Errorf("toSlug(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}
