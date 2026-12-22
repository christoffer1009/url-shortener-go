package domain

import (
	"crypto/sha256"
	"fmt"
	"math"
	"math/big"
	"strings"
	"testing"
)

func TestCryptoBase62Generator_UniquenessAndCharset(t *testing.T) {
	gen := NewCryptoBase62Generator()
	const sampleSize = 100_000

	seen := make(map[string]struct{}, sampleSize)
	for i := 0; i < sampleSize; i++ {
		code, err := gen.Generate(DefaultCodeLength)
		if err != nil {
			t.Fatalf("unexpected error on iteration %d: %v", i, err)
		}
		if len(code) != DefaultCodeLength {
			t.Fatalf("expected length %d, got %d (%q)", DefaultCodeLength, len(code), code)
		}
		for j := 0; j < len(code); j++ {
			if !strings.ContainsRune(Base62Alphabet, rune(code[j])) {
				t.Fatalf("character %q outside Base62 alphabet in %q", code[j], code)
			}
		}
		if _, dup := seen[code]; dup {
			t.Fatalf("unexpected collision for 7-char Base62 code %q within %d samples", code, sampleSize)
		}
		seen[code] = struct{}{}
	}
}

func TestCryptoBase62Generator_UniformDistribution(t *testing.T) {
	gen := NewCryptoBase62Generator()
	counts := make([]int, len(Base62Alphabet))
	const totalChars = 62_000 // expected 1000 per bucket

	s, err := gen.Generate(totalChars)
	if err != nil {
		t.Fatalf("generate failed: %v", err)
	}
	for i := 0; i < len(s); i++ {
		idx := strings.IndexByte(Base62Alphabet, s[i])
		if idx < 0 {
			t.Fatalf("invalid char %q", s[i])
		}
		counts[idx]++
	}

	expected := float64(totalChars) / float64(len(Base62Alphabet))
	var chiSq float64
	for _, c := range counts {
		diff := float64(c) - expected
		chiSq += (diff * diff) / expected
	}
	// With df=61, critical value at p=0.0001 is ~113. A modulo-biased generator exceeds 1500+.
	if math.IsNaN(chiSq) || chiSq > 120 {
		t.Fatalf("distribution looks non-uniform: chi-square = %.2f (expected < 120)", chiSq)
	}
}

// TestLegacy2024Algorithm_DemonstratesCollisionBug reproduces the exact 2024 shortener
// algorithm (SHA-256 -> uint64 -> decimal ASCII -> Base58[:8]) to prove why it was replaced.
func TestLegacy2024Algorithm_DemonstratesCollisionBug(t *testing.T) {
	const sampleSize = 10_000
	seen := make(map[string]struct{}, sampleSize)
	collisions := 0

	for i := 0; i < sampleSize; i++ {
		u := fmt.Sprintf("https://example.com/articles/%d", i)
		code := legacy2024Generate(u)
		if _, dup := seen[code]; dup {
			collisions++
		} else {
			seen[code] = struct{}{}
		}
	}

	if collisions < 100 {
		t.Fatalf("expected legacy 2024 algorithm to exhibit heavy collisions (>100 in 10k), got %d", collisions)
	}
	t.Logf("Legacy 2024 algorithm produced %d collisions in %d URLs (%.2f%%)", collisions, sampleSize, float64(collisions)*100/sampleSize)
}

func legacy2024Generate(originalURL string) string {
	sum := sha256.Sum256([]byte(originalURL))
	num := new(big.Int).SetBytes(sum[:]).Uint64()
	asciiDecimal := []byte(fmt.Sprintf("%d", num))
	encoded := encodeBase58Bitcoin(asciiDecimal)
	if len(encoded) < 8 {
		return encoded
	}
	return encoded[:8]
}

func encodeBase58Bitcoin(input []byte) string {
	const alphabet = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"
	x := new(big.Int).SetBytes(input)
	base := big.NewInt(58)
	mod := new(big.Int)
	var out []byte
	for x.Sign() > 0 {
		x.DivMod(x, base, mod)
		out = append(out, alphabet[mod.Int64()])
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return string(out)
}

func BenchmarkCryptoBase62Generate(b *testing.B) {
	gen := NewCryptoBase62Generator()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := gen.Generate(DefaultCodeLength); err != nil {
			b.Fatal(err)
		}
	}
}
