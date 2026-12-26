// WorkLedger Zero-Knowledge Wage Compliance Circuit (Noir)
//
// Proves without revealing the worker's exact salary or salt:
//   1. The committed salary meets or exceeds the destination country's minimum wage.
//   2. The actual wage paid meets or exceeds the contracted salary.
//   3. The public `wage_commitment` matches `pedersen_hash([contracted_salary, salt])`.

use std::hash::pedersen_hash;

fn main(
    // Private inputs (known only to employer, worker, and regulator)
    contracted_salary_stroops: u64,
    paid_salary_stroops: u64,
    salt: Field,
    // Public inputs (verified on-chain by Soroban ZkWageVerifier)
    min_wage_stroops: pub u64,
    wage_commitment: pub Field,
) {
    assert(contracted_salary_stroops >= min_wage_stroops);
    assert(paid_salary_stroops >= contracted_salary_stroops);

    let computed = pedersen_hash([contracted_salary_stroops as Field, salt]);
    assert(computed == wage_commitment);
}
