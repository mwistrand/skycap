package httpclient

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/idna"
)

func httpOrigin(u *url.URL) string {
	port := u.Port()
	switch u.Scheme {
	case "https":
		if port == "" {
			port = "443"
		}
	case "http":
		if port == "" {
			port = "80"
		}
	default:
		return ""
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		return ""
	}

	host := u.Hostname()
	if strings.HasPrefix(u.Host, "[") {
		ip, err := netip.ParseAddr(host)
		if err != nil || !ip.Is6() {
			return ""
		}
		host = ip.String()
	} else {
		ascii, err := idna.Lookup.ToASCII(host)
		name := strings.TrimSuffix(ascii, ".")
		if err != nil || len(name) > 253 {
			return ""
		}
		for label := range strings.SplitSeq(name, ".") {
			if len(label) == 0 || len(label) > 63 {
				return ""
			}
		}
		// net/http sends ASCII hostnames verbatim. Reject malformed A-labels
		// that IDNA would silently rewrite into another ASCII hostname.
		if utf8.RuneCountInString(host) == len(host) && ascii != strings.ToLower(host) {
			return ""
		}
		host = ascii
	}
	return u.Scheme + "://" + net.JoinHostPort(host, strconv.FormatUint(n, 10))
}

// SameOriginRedirect keeps API credentials and replayable request bodies on the configured origin.
func SameOriginRedirect(req *http.Request, via []*http.Request) error {
	origin := httpOrigin(via[0].URL)
	if origin == "" || origin != httpOrigin(req.URL) {
		return http.ErrUseLastResponse
	}
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	return nil
}
