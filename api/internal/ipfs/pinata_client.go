package ipfs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"time"
)

const pinataBaseURL = "https://api.pinata.cloud"
const ipfsGateway  = "https://gateway.pinata.cloud/ipfs"

// PinataClient is the production implementation of Client using Pinata's API.
type PinataClient struct {
	apiKey    string
	secretKey string
	http      *http.Client
}

func NewPinataClient() (*PinataClient, error) {
	apiKey := os.Getenv("PINATA_API_KEY")
	secretKey := os.Getenv("PINATA_SECRET_KEY")
	if apiKey == "" || secretKey == "" {
		return nil, fmt.Errorf("PINATA_API_KEY and PINATA_SECRET_KEY are required")
	}
	return &PinataClient{
		apiKey:    apiKey,
		secretKey: secretKey,
		http:      &http.Client{Timeout: 60 * time.Second},
	}, nil
}

// Upload pins a file to IPFS via Pinata and returns its CID (v1, base32).
func (c *PinataClient) Upload(ctx context.Context, name string, r io.Reader) (string, error) {
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)

	part, err := writer.CreateFormFile("file", name)
	if err != nil {
		return "", fmt.Errorf("creating form file: %w", err)
	}
	if _, err := io.Copy(part, r); err != nil {
		return "", fmt.Errorf("copying file: %w", err)
	}

	// Pinata metadata
	meta, _ := json.Marshal(map[string]any{
		"name":    name,
		"keyvalues": map[string]string{"source": "workledger"},
	})
	_ = writer.WriteField("pinataMetadata", string(meta))
	writer.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		pinataBaseURL+"/pinning/pinFileToIPFS", body)
	if err != nil {
		return "", fmt.Errorf("building request: %w", err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("pinata_api_key", c.apiKey)
	req.Header.Set("pinata_secret_api_key", c.secretKey)

	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("pinata upload: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("pinata error %d: %s", resp.StatusCode, string(b))
	}

	var result struct {
		IpfsHash string `json:"IpfsHash"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("decoding pinata response: %w", err)
	}

	return result.IpfsHash, nil
}

// VerifyDocumentHash fetches the document at cid from the IPFS gateway
// and verifies that its SHA-256 matches expectedHash.
func (c *PinataClient) VerifyDocumentHash(ctx context.Context, cid, expectedHash string) (bool, error) {
	url := fmt.Sprintf("%s/%s", ipfsGateway, cid)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false, fmt.Errorf("building request: %w", err)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return false, fmt.Errorf("fetching from IPFS: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("IPFS gateway returned %d for CID %s", resp.StatusCode, cid)
	}

	h := sha256.New()
	if _, err := io.Copy(h, resp.Body); err != nil {
		return false, fmt.Errorf("hashing document: %w", err)
	}

	actual := hex.EncodeToString(h.Sum(nil))
	return actual == expectedHash, nil
}

// GatewayURL returns the Pinata gateway URL for a given CID.
func (c *PinataClient) GatewayURL(cid string) string {
	return fmt.Sprintf("%s/%s", ipfsGateway, cid)
}
