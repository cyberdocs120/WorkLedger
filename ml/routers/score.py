"""FastAPI router for scoring endpoints."""

from fastapi import APIRouter, HTTPException, Path, Query
from ..schemas.contract import (
    ContractScoreInput,
    ContractScoreResult,
    EmployerScoreResult,
    WageAnomalyInput,
    WageAnomalyResult,
)
from ..models.contract_scorer import (
    score_contract,
    score_employer_credibility,
    WAGE_REFERENCE,
    MODEL_VERSION,
)

router = APIRouter(prefix="/score", tags=["scoring"])


@router.post("/contract", response_model=ContractScoreResult)
async def score_contract_endpoint(body: ContractScoreInput) -> ContractScoreResult:
    """
    Score a new labour contract for fraud risk.

    Called by the Go API before committing a contract on-chain.
    A high score does NOT block the contract — it flags it for human review
    and displays a warning on the employer dashboard.
    """
    risk_score, flags = score_contract(
        job_category=body.job_category,
        destination_country=body.destination_country,
        monthly_salary_usdc=body.monthly_salary_usdc,
        duration_months=body.duration_months,
        employer_dispute_rate=body.employer_dispute_rate,
        employer_missed_pay_rate=body.employer_missed_pay_rate,
        employer_underpayment_rate=body.employer_underpayment_rate,
        employer_total_contracts=body.employer_total_contracts,
    )
    return ContractScoreResult(
        score=risk_score,
        flags=flags,
        model_version=MODEL_VERSION,
    )


@router.get("/employer/{employer_address}", response_model=EmployerScoreResult)
async def score_employer(
    employer_address: str = Path(..., description="Stellar address of the employer"),
    total_contracts: int = Query(0, ge=0),
    dispute_rate: float = Query(0.0, ge=0.0, le=1.0),
    missed_pay_rate: float = Query(0.0, ge=0.0, le=1.0),
    underpayment_rate: float = Query(0.0, ge=0.0, le=1.0),
) -> EmployerScoreResult:
    """
    Return the credibility score for an employer based on their on-chain history.

    The Go API passes aggregated stats (dispute_rate, missed_pay_rate, etc.)
    as query params after querying PostgreSQL.
    """
    credibility_score, flags = score_employer_credibility(
        total_contracts=total_contracts,
        dispute_rate=dispute_rate,
        missed_pay_rate=missed_pay_rate,
        underpayment_rate=underpayment_rate,
    )
    return EmployerScoreResult(
        credibility_score=credibility_score,
        total_contracts=total_contracts,
        dispute_rate=dispute_rate,
        missed_pay_rate=missed_pay_rate,
        underpayment_rate=underpayment_rate,
        flags=flags,
        model_version=MODEL_VERSION,
    )


@router.post("/wage-anomaly", response_model=WageAnomalyResult)
async def detect_wage_anomaly(body: WageAnomalyInput) -> WageAnomalyResult:
    """
    Check if a proposed salary is anomalous for the job category and country.
    Used by the employer dashboard to warn before submission.
    """
    ref_key = (body.job_category, body.destination_country)
    ref = WAGE_REFERENCE.get(ref_key)

    if ref is None:
        raise HTTPException(
            status_code=404,
            detail=f"No wage reference for {body.job_category} in {body.destination_country}",
        )

    ref_min, ref_median, ref_max = ref
    is_anomalous = body.monthly_salary_usdc < ref_min

    # Percentile within reference range
    pct = (body.monthly_salary_usdc - ref_min) / max(ref_max - ref_min, 1) * 100
    pct = max(0.0, min(100.0, pct))

    flags = []
    if is_anomalous:
        flags.append(
            f"${body.monthly_salary_usdc:.0f}/mo is below the reference minimum "
            f"of ${ref_min:.0f}/mo for {body.job_category} in {body.destination_country}"
        )

    return WageAnomalyResult(
        is_anomalous=is_anomalous,
        percentile=round(pct, 1),
        reference_min_usdc=ref_min,
        reference_median_usdc=ref_median,
        reference_max_usdc=ref_max,
        flags=flags,
    )
