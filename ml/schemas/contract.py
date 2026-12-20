"""Pydantic schemas for ML service request/response bodies."""

from pydantic import BaseModel, Field
from typing import Optional


class ContractScoreInput(BaseModel):
    """Input to the contract fraud scorer."""
    employer_address: str = Field(..., description="Stellar address of employer")
    job_category: str = Field(..., description="Job category from ContractRegistry enum")
    destination_country: str = Field(..., min_length=2, max_length=2, description="ISO 3166-1 alpha-2")
    monthly_salary_usdc: float = Field(..., gt=0, description="Monthly salary in USDC")
    duration_months: int = Field(..., ge=1, le=60, description="Contract duration in months")
    employer_dispute_rate: float = Field(0.0, ge=0.0, le=1.0, description="Historical dispute rate")
    employer_missed_pay_rate: float = Field(0.0, ge=0.0, le=1.0, description="Historical missed payment rate")
    employer_underpayment_rate: float = Field(0.0, ge=0.0, le=1.0, description="Historical underpayment rate")
    employer_total_contracts: int = Field(0, ge=0, description="Total prior contracts for employer")


class ContractScoreResult(BaseModel):
    """
    Fraud risk assessment for a new contract.

    score: 0.0 (low risk) → 1.0 (high risk)
    flags: human-readable reasons surfaced to the employer dashboard and
           the labour regulator. Never shown to the worker in raw form.
    """
    score: float = Field(..., ge=0.0, le=1.0)
    flags: list[str] = Field(default_factory=list)
    model_version: str


class EmployerScoreResult(BaseModel):
    """
    Employer credibility score derived from on-chain history.

    credibility_score: 0.0 (unreliable) → 1.0 (trustworthy)
    Based on: dispute rate, missed payment rate, underpayment frequency,
    contract completion rate, and time-on-platform.
    """
    credibility_score: float = Field(..., ge=0.0, le=1.0)
    total_contracts: int
    dispute_rate: float
    missed_pay_rate: float
    underpayment_rate: float
    flags: list[str] = Field(default_factory=list)
    model_version: str


class WageAnomalyInput(BaseModel):
    """Input to the wage anomaly detector."""
    job_category: str
    destination_country: str
    monthly_salary_usdc: float
    duration_months: int


class WageAnomalyResult(BaseModel):
    """
    Wage anomaly assessment.

    is_anomalous: True if the salary is statistically anomalous for
    this job category and destination country.
    percentile: where this salary falls in the reference distribution
    (0 = lowest, 100 = highest).
    """
    is_anomalous: bool
    percentile: float
    reference_min_usdc: float
    reference_median_usdc: float
    reference_max_usdc: float
    flags: list[str] = Field(default_factory=list)
