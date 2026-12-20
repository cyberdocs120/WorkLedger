package fraud

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHTTPScorer_ScoreContract_SnakeCaseAndSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/score/contract" || r.Method != http.MethodPost {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}

		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		for _, key := range []string{
			"employer_address",
			"job_category",
			"destination_country",
			"monthly_salary_usdc",
			"duration_months",
		} {
			if _, ok := payload[key]; !ok {
				t.Fatalf("expected snake_case field %q in payload, got %v", key, payload)
			}
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"score":         0.72,
			"flags":         []string{"Below reference minimum"},
			"model_version": "0.1.0-synthetic",
		})
	}))
	defer srv.Close()

	scorer := NewHTTPScorer(srv.URL)
	res, err := scorer.ScoreContract(context.Background(), ContractScoreInput{
		EmployerAddress:    "GABC123",
		JobCategory:        "DomesticWork",
		DestinationCountry: "SA",
		MonthlySalaryUSDC:  150,
		DurationMonths:     12,
	})
	if err != nil {
		t.Fatalf("ScoreContract failed: %v", err)
	}
	if res.Score != 0.72 {
		t.Fatalf("expected score 0.72, got %v", res.Score)
	}
	if len(res.Flags) != 1 || res.ModelVersion != "0.1.0-synthetic" {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestHTTPScorer_ScoreContract_Non200ReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"detail":"validation error"}`, http.StatusUnprocessableEntity)
	}))
	defer srv.Close()

	scorer := NewHTTPScorer(srv.URL)
	if _, err := scorer.ScoreContract(context.Background(), ContractScoreInput{}); err == nil {
		t.Fatal("expected error for 422 response, got nil")
	}
}

func TestHTTPScorer_ScoreEmployer_SnakeCaseAndNon200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/score/employer/BAD" {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"credibility_score": 0.88,
			"total_contracts":   10,
			"dispute_rate":      0.1,
			"missed_pay_rate":   0.0,
			"underpayment_rate": 0.0,
			"flags":             []string{"Clean track record"},
			"model_version":     "0.1.0-synthetic",
		})
	}))
	defer srv.Close()

	scorer := NewHTTPScorer(srv.URL)
	res, err := scorer.ScoreEmployer(context.Background(), "GEMP1")
	if err != nil {
		t.Fatalf("ScoreEmployer failed: %v", err)
	}
	if res.CredibilityScore != 0.88 || res.TotalContracts != 10 {
		t.Fatalf("unexpected employer score: %+v", res)
	}

	if _, err := scorer.ScoreEmployer(context.Background(), "BAD"); err == nil {
		t.Fatal("expected error for 500 response, got nil")
	}
}
