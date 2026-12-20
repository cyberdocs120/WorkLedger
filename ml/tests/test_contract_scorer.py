"""Unit tests for the contract fraud scorer."""

import pytest
from ml.models.contract_scorer import score_contract, score_employer_credibility


def test_fair_salary_low_risk():
    score, flags = score_contract(
        job_category="Construction",
        destination_country="SA",
        monthly_salary_usdc=500,  # within reference range (300–900)
        duration_months=12,
    )
    assert score < 0.3
    assert not any("below" in f for f in flags)


def test_below_minimum_wage_flagged():
    score, flags = score_contract(
        job_category="DomesticWork",
        destination_country="SA",
        monthly_salary_usdc=100,  # below reference min of 200
        duration_months=12,
    )
    assert score > 0.4
    assert any("below" in f.lower() for f in flags)


def test_high_dispute_rate_employer_flagged():
    score, flags = score_contract(
        job_category="Construction",
        destination_country="AE",
        monthly_salary_usdc=550,
        duration_months=12,
        employer_dispute_rate=0.5,
        employer_total_contracts=20,
    )
    assert score > 0.4
    assert any("dispute" in f.lower() for f in flags)


def test_high_risk_destination_flagged():
    score, flags = score_contract(
        job_category="DomesticWork",
        destination_country="LY",  # Libya — ILO high-risk
        monthly_salary_usdc=350,
        duration_months=12,
    )
    assert score > 0.3
    assert any("high-risk" in f.lower() for f in flags)


def test_excessive_duration_flagged():
    score, flags = score_contract(
        job_category="Construction",
        destination_country="SA",
        monthly_salary_usdc=500,
        duration_months=36,  # > 24 months
    )
    assert any("unusually long" in f.lower() for f in flags)


def test_new_employer_uncertainty():
    score, flags = score_contract(
        job_category="Healthcare",
        destination_country="AE",
        monthly_salary_usdc=1200,
        duration_months=12,
        employer_total_contracts=0,
    )
    assert any("no prior" in f.lower() for f in flags)


def test_missed_pay_rate_flagged():
    score, flags = score_contract(
        job_category="DomesticWork",
        destination_country="AE",
        monthly_salary_usdc=380,
        duration_months=12,
        employer_missed_pay_rate=0.4,
        employer_total_contracts=10,
    )
    assert any("missed payment" in f.lower() for f in flags)


def test_score_bounded_zero_to_one():
    for salary in [0, 1, 100, 500, 5000]:
        score, _ = score_contract(
            job_category="Construction",
            destination_country="SA",
            monthly_salary_usdc=salary,
            duration_months=12,
        )
        assert 0.0 <= score <= 1.0, f"score out of bounds for salary={salary}: {score}"


def test_zero_salary_flagged():
    score, flags = score_contract(
        job_category="Construction",
        destination_country="SA",
        monthly_salary_usdc=0,
        duration_months=12,
    )
    assert score >= 0.8
    assert any("zero" in f.lower() for f in flags)


def test_employer_credibility_new_and_high_risk():
    new_score, new_flags = score_employer_credibility(total_contracts=0)
    assert new_score == 0.75
    assert any("new employer" in f.lower() for f in new_flags)

    clean_score, clean_flags = score_employer_credibility(total_contracts=10)
    assert clean_score == 1.0
    assert any("clean" in f.lower() for f in clean_flags)

    bad_score, bad_flags = score_employer_credibility(
        total_contracts=10,
        dispute_rate=0.5,
        missed_pay_rate=0.4,
        underpayment_rate=0.3,
    )
    assert bad_score < 0.4
    assert len(bad_flags) == 3
