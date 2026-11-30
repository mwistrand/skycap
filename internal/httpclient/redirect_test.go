package httpclient

import (
	"net/http"
	"testing"
)

func TestRedirectRequiresSameOrigin(t *testing.T) {
	start, err := http.NewRequest("POST", "https://api.example.test/v1", nil)
	if err != nil {
		t.Fatal(err)
	}
	via := []*http.Request{start}
	for _, tc := range []struct {
		url     string
		allowed bool
	}{
		{"https://api.example.test/v2", true},
		{"http://api.example.test/v1", false},
		{"https://api.example.test:444/v1", false},
		{"https://other.example.test/v1", false},
	} {
		req, err := http.NewRequest("POST", tc.url, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := SameOriginRedirect(req, via) == nil; got != tc.allowed {
			t.Errorf("redirect to %s allowed = %t", tc.url, got)
		}
	}
}

func TestCanonicalRedirectOrigins(t *testing.T) {
	for _, tc := range []struct {
		from, to string
		allowed  bool
	}{
		{"https://jira.example", "https://JIRA.example:443", true},
		{"http://jira.example:80", "http://jira.example", true},
		{"https://bücher.example", "https://xn--bcher-kva.example", true},
		{"https://σ.example", "https://ς.example", false},
		{"https://[::1]", "https://[0:0:0:0:0:0:0:1]:443", true},
		{"https://jira.example.", "https://JIRA.example.:443", true},
		{"https://jira.example.", "https://jira.example", false},
		{"https://a..example", "https://a..example", false},
		{"https://jira.example:99999", "https://jira.example:99999", false},
		{"https://xn--abc-.example", "https://abc.example", false},
	} {
		from, err := http.NewRequest("POST", tc.from, nil)
		if err != nil {
			t.Fatal(err)
		}
		to, err := http.NewRequest("POST", tc.to, nil)
		if err != nil {
			t.Fatal(err)
		}
		if allowed := SameOriginRedirect(to, []*http.Request{from}) == nil; allowed != tc.allowed {
			t.Errorf("%s -> %s allowed = %t", tc.from, tc.to, allowed)
		}
	}
}
