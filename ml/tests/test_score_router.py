"""FastAPI integration tests for ML scoring endpoints."""

from fastapi.testclient import TestClient
from ml.main import app

client = TestClient(app)


def test_health_endpoint():
    resp = client.get("/health")
    assert resp.status_code == 200
    assert resp.json()["status"] == "ok"


def test_score_contract_endpoint_with_employer_history():
    resp = client.post(
        "/score/contract",
        json={
            "employer_address": "GABC123",
            "job_category": "Construction",
            "destination_country": "AE",
            "monthly_salary_usdc": 550.0,
            "duration_months": 12,
            "employer_dispute_rate": 0.5,
            "employer_total_contracts": 10,
        },
    )
    assert resp.status_code == 200
    data = resp.json()
    assert data["score"] > 0.4
    assert any("dispute" in f.lower() for f in data["flags"])


def test_score_employer_endpoint_with_query_params():
    resp = client.get(
        "/score/employer/GABC123",
        params={"total_contracts": 12, "dispute_rate": 0.5, "missed_pay_rate": 0.3},
    )
    assert resp.status_code == 200
    data = resp.json()
    assert data["total_contracts"] == 12
    assert data["credibility_score"] < 0.6
    assert any("dispute" in f.lower() for f in data["flags"])


def test_wage_anomaly_endpoint():
    resp = client.post(
        "/score/wage-anomaly",
        json={
            "job_category": "DomesticWork",
            "destination_country": "SA",
            "monthly_salary_usdc": 150.0,
            "duration_months": 12,
        },
    )
    assert resp.status_code == 200
    data = resp.json()
    assert data["is_anomalous"] is True
    assert data["reference_min_usdc"] == 200.0
