package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestURLValidator_ValidateURL(t *testing.T) {
	v := NewURLValidator("https://short.dev", false)

	tests := []struct {
		name    string
		input   string
		wantErr error
	}{
		{name: "valid https", input: "https://go.dev/doc/effective_go", wantErr: nil},
		{name: "valid http with query", input: "http://example.com/search?q=go&page=2", wantErr: nil},
		{name: "empty", input: "   ", wantErr: ErrInvalidURL},
		{name: "javascript scheme blocked", input: "javascript:alert(1)", wantErr: ErrInvalidURL},
		{name: "data scheme blocked", input: "data:text/html,<script>alert(1)</script>", wantErr: ErrInvalidURL},
		{name: "file scheme blocked", input: "file:///etc/passwd", wantErr: ErrInvalidURL},
		{name: "missing host", input: "https:///only-path", wantErr: ErrInvalidURL},
		{name: "embedded credentials blocked", input: "https://user:pass@example.com/secret", wantErr: ErrInvalidURL},
		{name: "self redirect loop blocked", input: "https://short.dev/abc1234", wantErr: ErrInvalidURL},
		{name: "localhost blocked", input: "http://localhost:8080/admin", wantErr: ErrInvalidURL},
		{name: "loopback ipv4 blocked", input: "http://127.0.0.1/internal", wantErr: ErrInvalidURL},
		{name: "private rfc1918 blocked", input: "http://192.168.1.10/router", wantErr: ErrInvalidURL},
		{name: "private 10.x blocked", input: "http://10.0.0.5/metrics", wantErr: ErrInvalidURL},
		{name: "ipv6 loopback blocked", input: "http://[::1]:8080/", wantErr: ErrInvalidURL},
		{name: "exceeds max length", input: "https://example.com/" + strings.Repeat("a", MaxURLLength), wantErr: ErrInvalidURL},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := v.ValidateURL(tc.input)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("expected error %v, got %v (url=%q)", tc.wantErr, err, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got == "" {
				t.Fatal("expected normalized URL, got empty string")
			}
		})
	}
}

func TestURLValidator_AllowPrivateURLsOption(t *testing.T) {
	v := NewURLValidator("https://short.dev", true)
	if _, err := v.ValidateURL("http://127.0.0.1:9000/test"); err != nil {
		t.Fatalf("expected private URL allowed when allowPrivateURLs=true, got %v", err)
	}
}

func TestURLValidator_ValidateAlias(t *testing.T) {
	v := NewURLValidator("https://short.dev", false)

	tests := []struct {
		name    string
		alias   string
		wantErr error
	}{
		{name: "empty optional", alias: "", wantErr: nil},
		{name: "valid slug", alias: "go-124_release", wantErr: nil},
		{name: "too short", alias: "ab", wantErr: ErrInvalidAlias},
		{name: "too long", alias: strings.Repeat("a", 33), wantErr: ErrInvalidAlias},
		{name: "invalid chars", alias: "bad/alias", wantErr: ErrInvalidAlias},
		{name: "leading hyphen rejected", alias: "-leading", wantErr: ErrInvalidAlias},
		{name: "reserved api", alias: "api", wantErr: ErrReservedAlias},
		{name: "reserved health uppercase", alias: "HEALTH", wantErr: ErrReservedAlias},
		{name: "reserved docs", alias: "docs", wantErr: ErrReservedAlias},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := v.ValidateAlias(tc.alias)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("alias=%q: expected %v, got %v", tc.alias, tc.wantErr, err)
			}
		})
	}
}

func TestNormalizeReferrer(t *testing.T) {
	if got := NormalizeReferrer(""); got != "Direct" {
		t.Fatalf("expected Direct, got %q", got)
	}
	if got := NormalizeReferrer("https://GitHub.com/christoffer1009/url-shortener-go"); got != "github.com" {
		t.Fatalf("expected github.com, got %q", got)
	}
}
