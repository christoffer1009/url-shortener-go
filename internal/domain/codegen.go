package domain

import (
	"crypto/rand"
	"fmt"
	"math/big"
)

const (
	// Base62Alphabet contains URL-safe alphanumeric characters (62^7 = 3.52 trillion codes).
	Base62Alphabet    = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	DefaultCodeLength = 7
)

var base62Max = big.NewInt(int64(len(Base62Alphabet)))

// CodeGenerator creates random short codes.
type CodeGenerator interface {
	Generate(length int) (string, error)
}

// CryptoBase62Generator produces unbiased URL-safe Base62 codes via crypto/rand.
type CryptoBase62Generator struct{}

// NewCryptoBase62Generator returns the production CSPRNG Base62 generator.
func NewCryptoBase62Generator() *CryptoBase62Generator {
	return &CryptoBase62Generator{}
}

// Generate returns a cryptographically random Base62 string of the given length
// using rejection sampling (crypto/rand.Int) to avoid modulo bias.
func (g *CryptoBase62Generator) Generate(length int) (string, error) {
	if length <= 0 {
		length = DefaultCodeLength
	}

	buf := make([]byte, length)
	for i := range buf {
		n, err := rand.Int(rand.Reader, base62Max)
		if err != nil {
			return "", fmt.Errorf("crypto/rand failed: %w", err)
		}
		buf[i] = Base62Alphabet[n.Int64()]
	}
	return string(buf), nil
}
