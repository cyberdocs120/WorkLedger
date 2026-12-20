package auth

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// ValidatePublicKeyBase64 checks that publicKeyBase64 decodes to a 32-byte Ed25519 public key.
func ValidatePublicKeyBase64(publicKeyBase64 string) (ed25519.PublicKey, error) {
	raw, err := base64.StdEncoding.DecodeString(publicKeyBase64)
	if err != nil {
		return nil, fmt.Errorf("decoding base64 public key: %w", err)
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("invalid public key length: got %d, want %d", len(raw), ed25519.PublicKeySize)
	}
	return ed25519.PublicKey(raw), nil
}

// VerifyWorkerSignature verifies a base64-encoded Ed25519 signature over payload
// against the worker's registered base64-encoded Ed25519 public key.
func VerifyWorkerSignature(publicKeyBase64, payload, signatureBase64 string) (bool, error) {
	pubKey, err := ValidatePublicKeyBase64(publicKeyBase64)
	if err != nil {
		return false, err
	}

	sig, err := base64.StdEncoding.DecodeString(signatureBase64)
	if err != nil {
		return false, fmt.Errorf("decoding base64 signature: %w", err)
	}
	if len(sig) != ed25519.SignatureSize {
		return false, fmt.Errorf("invalid signature length: got %d, want %d", len(sig), ed25519.SignatureSize)
	}

	return ed25519.Verify(pubKey, []byte(payload), sig), nil
}

// IssueWorkerJWT issues a short-lived HS256 JWT for an authenticated worker.
func IssueWorkerJWT(secret, workerIDHash string, ttl time.Duration) (string, error) {
	if secret == "" {
		return "", fmt.Errorf("JWT secret must not be empty")
	}
	now := time.Now().UTC()
	claims := jwt.MapClaims{
		"sub":  workerIDHash,
		"role": "worker",
		"iat":  now.Unix(),
		"exp":  now.Add(ttl).Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(secret))
}
