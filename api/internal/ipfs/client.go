package ipfs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
)

// Client is the abstraction over IPFS operations.
// The concrete implementation uses Pinata's HTTP API.
type Client interface {
	// Upload pins a file to IPFS and returns its CID.
	Upload(ctx context.Context, name string, r io.Reader) (cid string, err error)
	// VerifyDocumentHash fetches the document at cid and verifies its SHA-256
	// matches expectedHash. Returns false (not error) if hash mismatches.
	VerifyDocumentHash(ctx context.Context, cid, expectedHash string) (bool, error)
	// GatewayURL returns the HTTP gateway URL for a given CID.
	GatewayURL(cid string) string
}

// HashDocument computes the SHA-256 hex of a document for the terms_hash field.
func HashDocument(r io.Reader) (string, error) {
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		return "", fmt.Errorf("hashing document: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
