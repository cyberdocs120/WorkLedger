package fraud

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// Scorer calls the Python ML microservice to score a contract for fraud risk.
type Scorer interface {
	ScoreContract(ctx context.Context, input ContractScoreInput) (*ContractScoreResult, error)
	ScoreEmployer(ctx context.Context, employerAddress string) (*EmployerScoreResult, error)
}

// ContractScoreInput is the payload sent to the ML service.
// JSON tags use snake_case to match the Python FastAPI Pydantic schema.
type ContractScoreInput struct {
	EmployerAddress          string  `json:"employer_address"`
	JobCategory              string  `json:"job_category"`
	DestinationCountry       string  `json:"destination_country"`
	MonthlySalaryUSDC        float64 `json:"monthly_salary_usdc"`
	DurationMonths           int     `json:"duration_months"`
	EmployerDisputeRate      float64 `json:"employer_dispute_rate,omitempty"`
	EmployerMissedPayRate    float64 `json:"employer_missed_pay_rate,omitempty"`
	EmployerUnderpaymentRate float64 `json:"employer_underpayment_rate,omitempty"`
	EmployerTotalContracts   int     `json:"employer_total_contracts,omitempty"`
}

// ContractScoreResult is the response from the ML service.
type ContractScoreResult struct {
	// Score from 0.0 (clean) to 1.0 (high risk).
	Score float64 `json:"score"`
	// Flags: human-readable reasons for the score.
	Flags        []string `json:"flags"`
	ModelVersion string   `json:"model_version,omitempty"`
}

type EmployerScoreResult struct {
	// CredibilityScore from 0.0 (unreliable) to 1.0 (trustworthy).
	CredibilityScore float64  `json:"credibility_score"`
	TotalContracts   int      `json:"total_contracts"`
	DisputeRate      float64  `json:"dispute_rate"`
	MissedPayRate    float64  `json:"missed_pay_rate"`
	UnderpaymentRate float64  `json:"underpayment_rate"`
	Flags            []string `json:"flags"`
	ModelVersion     string   `json:"model_version,omitempty"`
}

// HTTPScorer is the concrete implementation that calls the Python ML service.
type HTTPScorer struct {
	baseURL    string
	httpClient *http.Client
}

func NewHTTPScorer(baseURL string) *HTTPScorer {
	return &HTTPScorer{
		baseURL:    baseURL,
		httpClient: &http.Client{Timeout: 5 * time.Second},
	}
}

func (s *HTTPScorer) ScoreContract(ctx context.Context, input ContractScoreInput) (*ContractScoreResult, error) {
	body, err := json.Marshal(input)
	if err != nil {
		return nil, fmt.Errorf("marshaling score input: %w", err)
	}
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

	if resp.StatusCode != http.StatusOK {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return nil, fmt.Errorf("ML service returned %d: %s", resp.StatusCode, string(errBody))
	}

	var result ContractScoreResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decoding ML response: %w", err)
	}
	return &result, nil
}

func (s *HTTPScorer) ScoreEmployer(ctx context.Context, employerAddress string) (*EmployerScoreResult, error) {
	endpoint := fmt.Sprintf("%s/score/employer/%s", s.baseURL, url.PathEscape(employerAddress))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("building request: %w", err)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("calling ML service: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return nil, fmt.Errorf("ML service returned %d: %s", resp.StatusCode, string(errBody))
	}

	var result EmployerScoreResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decoding ML response: %w", err)
	}
	return &result, nil
}
