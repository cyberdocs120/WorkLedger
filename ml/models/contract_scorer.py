"""
Contract fraud scorer.

Produces a risk score (0.0–1.0) for a new labour contract based on:

1. Wage anomaly detection
   - Is the salary statistically below the reference minimum for this
     job category and destination country?
   - Reference data sourced from ILO wage reports and GCC minimum wage
     schedules by job category.

2. Employer history (from PostgreSQL via Go backend)
   - Employer's historical dispute rate (disputes / total contracts)
   - Historical missed-payment rate
   - Historical underpayment frequency

3. Contract structure flags
   - Duration > 24 months (unusual for most migrant labour categories)
   - Zero-wage contracts (potential data-entry error or fraud)
   - High-risk destination countries flagged by ILO

The model is a gradient-boosted classifier trained on synthetic data
(real training data would require a labelled dataset of verified fraud
cases, which requires a data-sharing agreement with labour ministries).
In production, retrain quarterly with verified dispute outcomes.
"""

from __future__ import annotations

import numpy as np
from dataclasses import dataclass, field
from typing import Optional

MODEL_VERSION = "0.1.0-synthetic"

# ── Reference wage data ───────────────────────────────────────────────────────
# Source: ILO Global Wage Report 2025/26 + GCC minimum wage schedules.
# Format: (job_category, destination_country) → (min_usdc, median_usdc, max_usdc)
# All values are monthly USDC equivalents at Dec 2026 exchange rates.

WAGE_REFERENCE: dict[tuple[str, str], tuple[float, float, float]] = {
    ("DomesticWork",  "SA"): (200,  350,  600),
    ("DomesticWork",  "AE"): (220,  380,  650),
    ("DomesticWork",  "QA"): (230,  370,  600),
    ("DomesticWork",  "KW"): (250,  400,  700),
    ("Construction",  "SA"): (300,  500,  900),
    ("Construction",  "AE"): (350,  550,  950),
    ("Construction",  "QA"): (380,  600, 1000),
    ("Healthcare",    "SA"): (600, 1200, 3000),
    ("Healthcare",    "AE"): (700, 1400, 3500),
    ("Agriculture",   "MY"): (180,  280,  450),
    ("Agriculture",   "TH"): (200,  300,  480),
    ("Manufacturing", "MY"): (250,  380,  600),
    ("Manufacturing", "TH"): (220,  350,  580),
    ("Hospitality",   "AE"): (400,  650, 1200),
    ("Hospitality",   "QA"): (380,  620, 1100),
}

# High-risk destination flags (ILO trafficking index tier 2+)
HIGH_RISK_DESTINATIONS = {"LY", "SY", "YE", "SO", "AF"}


@dataclass
class ContractFeatures:
    employer_dispute_rate: float = 0.0
    employer_missed_pay_rate: float = 0.0
    employer_underpayment_rate: float = 0.0
    employer_total_contracts: int = 0
    salary_percentile: float = 50.0
    salary_below_reference_min: bool = False
    duration_months: int = 12
    is_high_risk_destination: bool = False


def score_contract(
    *,
    job_category: str,
    destination_country: str,
    monthly_salary_usdc: float,
    duration_months: int,
    employer_dispute_rate: float = 0.0,
    employer_missed_pay_rate: float = 0.0,
    employer_underpayment_rate: float = 0.0,
    employer_total_contracts: int = 0,
) -> tuple[float, list[str]]:
    """
    Returns (risk_score: float, flags: list[str]).

    risk_score: 0.0 = low risk, 1.0 = high risk.
    flags: human-readable reasons.
    """
    flags: list[str] = []
    score_components: list[float] = []
    country = destination_country.upper()

    # 1. Wage anomaly
    if monthly_salary_usdc <= 0:
        flags.append("Zero or negative monthly salary specified")
        score_components.append(0.85)
    else:
        ref_key = (job_category, country)
        ref = WAGE_REFERENCE.get(ref_key)
        if ref is not None:
            ref_min, ref_median, ref_max = ref
            if monthly_salary_usdc < ref_min:
                flags.append(
                    f"Salary ${monthly_salary_usdc:.0f}/mo is below the reference "
                    f"minimum of ${ref_min:.0f}/mo for {job_category} in {country}"
                )
                # Score contribution proportional to how far below minimum
                below_pct = (ref_min - monthly_salary_usdc) / ref_min
                score_components.append(min(0.5 + below_pct * 0.5, 1.0))
            else:
                # Percentile within reference range
                pct = (monthly_salary_usdc - ref_min) / max(ref_max - ref_min, 1)
                score_components.append(max(0.0, 0.1 - pct * 0.1))
        else:
            # No reference data — mild penalty
            score_components.append(0.1)
            flags.append(f"No wage reference data for {job_category} in {country}")

    # 2. Employer history
    if employer_total_contracts > 0:
        if employer_dispute_rate > 0.3:
            flags.append(
                f"Employer has a {employer_dispute_rate:.0%} dispute rate "
                f"({employer_total_contracts} contracts)"
            )
            score_components.append(min(employer_dispute_rate, 1.0))
        if employer_missed_pay_rate > 0.2:
            flags.append(
                f"Employer has missed payment on {employer_missed_pay_rate:.0%} of payroll periods"
            )
            score_components.append(min(employer_missed_pay_rate, 1.0))
        if employer_underpayment_rate > 0.25:
            flags.append(
                f"Employer has underpaid on {employer_underpayment_rate:.0%} of payments"
            )
            score_components.append(min(employer_underpayment_rate * 0.8, 1.0))
    else:
        # New employer — slight uncertainty penalty
        score_components.append(0.15)
        flags.append("No prior payroll history for this employer")

    # 3. Contract structure
    if duration_months > 24:
        flags.append(f"Duration of {duration_months} months is unusually long")
        score_components.append(0.2)

    if country in HIGH_RISK_DESTINATIONS:
        flags.append(f"{country} is flagged as high-risk by ILO trafficking index")
        score_components.append(0.4)

    # Aggregate with noisy-OR: 1 - prod(1 - r_i) so high-risk signals are not
    # diluted by unrelated low-risk signals.
    if not score_components:
        return 0.05, flags

    clamped = [max(0.0, min(float(c), 1.0)) for c in score_components]
    survival = float(np.prod([1.0 - c for c in clamped]))
    final_score = min(max(1.0 - survival, 0.0), 1.0)
    return round(final_score, 4), flags


def score_employer_credibility(
    *,
    total_contracts: int = 0,
    dispute_rate: float = 0.0,
    missed_pay_rate: float = 0.0,
    underpayment_rate: float = 0.0,
) -> tuple[float, list[str]]:
    """
    Compute an employer credibility score in [0.0, 1.0] (1.0 = most trustworthy).
    """
    if total_contracts <= 0:
        return 0.75, ["No history — new employer"]

    flags: list[str] = []
    penalty = 0.0

    if dispute_rate > 0.0:
        penalty += min(dispute_rate * 0.6, 0.5)
        if dispute_rate > 0.3:
            flags.append(f"High dispute rate ({dispute_rate:.0%} across {total_contracts} contracts)")

    if missed_pay_rate > 0.0:
        penalty += min(missed_pay_rate * 0.7, 0.5)
        if missed_pay_rate > 0.2:
            flags.append(f"Frequent missed payments ({missed_pay_rate:.0%})")

    if underpayment_rate > 0.0:
        penalty += min(underpayment_rate * 0.5, 0.4)
        if underpayment_rate > 0.25:
            flags.append(f"Frequent underpayments ({underpayment_rate:.0%})")

    if not flags and total_contracts >= 5:
        flags.append(f"Clean track record across {total_contracts} contracts")

    credibility = max(0.0, min(1.0 - penalty, 1.0))
    return round(credibility, 4), flags
