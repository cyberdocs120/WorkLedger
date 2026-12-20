package auth

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func deriveTestKeypair(workerIDHash, pin string) (ed25519.PublicKey, ed25519.PrivateKey) {
	h := sha256.Sum256([]byte(workerIDHash + ":" + pin))
	priv := ed25519.NewKeyFromSeed(h[:])
	pub := priv.Public().(ed25519.PublicKey)
	return pub, priv
}

func TestVerifyWorkerSignature_ValidAndTampered(t *testing.T) {
	workerID := "a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2"
	pub, priv := deriveTestKeypair(workerID, "123456")
	pubB64 := base64.StdEncoding.EncodeToString(pub)

	payload := "contract-123:" + workerID + ":evidence-hash"
	sig := ed25519.Sign(priv, []byte(payload))
	sigB64 := base64.StdEncoding.EncodeToString(sig)

	ok, err := VerifyWorkerSignature(pubB64, payload, sigB64)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !ok {
		t.Fatal("expected valid signature to verify")
	}

	okTampered, err := VerifyWorkerSignature(pubB64, payload+":tampered", sigB64)
	if err != nil {
		t.Fatalf("unexpected error on tampered payload: %v", err)
	}
	if okTampered {
		t.Fatal("expected tampered payload to fail verification")
	}
}

func TestVerifyWorkerSignature_InvalidInputs(t *testing.T) {
	if _, err := VerifyWorkerSignature("not-base64!", "msg", "AAAA"); err == nil {
		t.Fatal("expected error for invalid base64 public key")
	}
	shortKey := base64.StdEncoding.EncodeToString([]byte("short"))
	if _, err := VerifyWorkerSignature(shortKey, "msg", "AAAA"); err == nil {
		t.Fatal("expected error for wrong public key length")
	}
}

func TestIssueWorkerJWT(t *testing.T) {
	secret := "test-secret"
	workerID := "worker-hash-123"
	tokStr, err := IssueWorkerJWT(secret, workerID, 15*time.Minute)
	if err != nil {
		t.Fatalf("IssueWorkerJWT failed: %v", err)
	}

	parsed, err := jwt.Parse(tokStr, func(tok *jwt.Token) (any, error) {
		return []byte(secret), nil
	})
	if err != nil || !parsed.Valid {
		t.Fatalf("expected valid JWT, got err=%v", err)
	}
	claims := parsed.Claims.(jwt.MapClaims)
	if claims["sub"] != workerID || claims["role"] != "worker" {
		t.Fatalf("unexpected claims: %v", claims)
	}
}
