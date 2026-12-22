package domain

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
)

const (
	MaxURLLength   = 2048
	MinAliasLength = 3
	MaxAliasLength = 32
)

var aliasPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{2,31}$`)

var reservedAliases = map[string]struct{}{
	"api":          {},
	"assets":       {},
	"docs":         {},
	"favicon.ico":  {},
	"health":       {},
	"metrics":      {},
	"openapi.yaml": {},
	"ready":        {},
	"robots.txt":   {},
	"static":       {},
}

// URLValidator validates target URLs and optional custom aliases.
type URLValidator struct {
	selfHost         string
	allowPrivateURLs bool
}

// NewURLValidator builds a validator that prevents open-redirect schemes,
// self-redirect loops, and optionally private/loopback targets.
func NewURLValidator(baseURL string, allowPrivateURLs bool) *URLValidator {
	var selfHost string
	if parsed, err := url.Parse(baseURL); err == nil {
		selfHost = strings.ToLower(parsed.Hostname())
	}
	return &URLValidator{
		selfHost:         selfHost,
		allowPrivateURLs: allowPrivateURLs,
	}
}

// ValidateURL ensures the URL is well-formed HTTP(S), within length limits,
// and not pointing to forbidden schemes, itself, or private networks.
func (v *URLValidator) ValidateURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("%w: URL cannot be empty", ErrInvalidURL)
	}
	if len(trimmed) > MaxURLLength {
		return "", fmt.Errorf("%w: URL exceeds maximum length of %d characters", ErrInvalidURL, MaxURLLength)
	}

	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("%w: malformed URL", ErrInvalidURL)
	}

	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("%w: only http and https schemes are allowed", ErrInvalidURL)
	}

	host := strings.ToLower(parsed.Hostname())
	if host == "" {
		return "", fmt.Errorf("%w: host is required", ErrInvalidURL)
	}
	if parsed.User != nil {
		return "", fmt.Errorf("%w: embedded credentials in URL are not allowed", ErrInvalidURL)
	}

	if v.selfHost != "" && host == v.selfHost {
		return "", fmt.Errorf("%w: cannot shorten URLs pointing to this shortener host", ErrInvalidURL)
	}

	if !v.allowPrivateURLs && isPrivateOrLocalHost(host) {
		return "", fmt.Errorf("%w: private or loopback addresses are not allowed", ErrInvalidURL)
	}

	return parsed.String(), nil
}

// ValidateAlias checks custom alias syntax and reserved route names.
func (v *URLValidator) ValidateAlias(alias string) (string, error) {
	trimmed := strings.TrimSpace(alias)
	if trimmed == "" {
		return "", nil
	}
	if len(trimmed) < MinAliasLength || len(trimmed) > MaxAliasLength {
		return "", fmt.Errorf("%w: alias must be between %d and %d characters", ErrInvalidAlias, MinAliasLength, MaxAliasLength)
	}
	if !aliasPattern.MatchString(trimmed) {
		return "", fmt.Errorf("%w: alias must start with a letter or digit and use only letters, digits, '-' or '_'", ErrInvalidAlias)
	}
	if _, reserved := reservedAliases[strings.ToLower(trimmed)]; reserved {
		return "", fmt.Errorf("%w: %q cannot be used as an alias", ErrReservedAlias, trimmed)
	}
	return trimmed, nil
}

// NormalizeReferrer extracts a safe display source ("Direct" or host) from HTTP Referer.
func NormalizeReferrer(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "Direct"
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Hostname() == "" {
		return "Direct"
	}
	return strings.ToLower(parsed.Hostname())
}

func isPrivateOrLocalHost(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return true
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified()
}
