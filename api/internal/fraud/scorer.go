package fraud

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"bytes"
	"time"
)

// Scorer calls the Python ML microservice to score a contract for fraud risk.
type Scorer interface {
	ScoreContract(ctx context.Context, input ContractScoreInput) (*ContractScoreResult, error)
	ScoreEmployer(ctx context.Context, employerAddress string) (*EmployerScoreResult, error)
}

// ContractScoreInput is the payload sent to the ML service.
type ContractScoreInput struct {
	EmployerAddress    string  `json:"employerAddress"`
	JobCategory        string  `json:"jobCategory"`
	DestinationCountry string  `json:"destinationCountry"`
	MonthlySalaryUSDC  float64 `json:"monthlySalaryUsdc"`
	DurationMonths     int     `json:"durationMonths"`
}

// ContractScoreResult is the response from the ML service.
type ContractScoreResult struct {
	// Score from 0.0 (clean) to 1.0 (high risk).
	Score float64  `json:"score"`
	// Flags: human-readable reasons for the score.
	Flags []string `json:"flags"`
}

type EmployerScoreResult struct {
	// CredibilityScore from 0.0 (unreliable) to 1.0 (trustworthy).
	CredibilityScore float64  `json:"credibilityScore"`
	TotalContracts   int      `json:"totalContracts"`
	DisputeRate      float64  `json:"disputeRate"`
	MissedPayRate    float64  `json:"missedPayRate"`
	Flags            []string `json:"flags"`
}

// HTTPScorer is the concrete implementation that calls the Python ML service.
type HTTPScorer struct {
	baseURL    string
	httpClient *http.Client
}

func NewHTTPScorer(baseURL string) *HTTPScorer {
	return &HTTPScorer{
		baseURL: baseURL,
		httpClient: &http.Client{Timeout: 5 * time.Second},
	}
}

func (s *HTTPScorer) ScoreContract(ctx context.Context, input ContractScoreInput) (*ContractScoreResult, error) {
	body, _ := json.Marshal(input)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		s.baseURL+"/score/contract", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("building request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("calling ML service: %w", err)
	}
	defer resp.Body.Close()

	var result ContractScoreResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decoding ML response: %w", err)
	}
	return &result, nil
}

func (s *HTTPScorer) ScoreEmployer(ctx context.Context, employerAddress string) (*EmployerScoreResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		fmt.Sprintf("%s/score/employer/%s", s.baseURL, employerAddress), nil)
	if err != nil {
		return nil, err
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var result EmployerScoreResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}
	return &result, nil
}
