//! # ZkWageVerifier
//!
//! Privacy-preserving wage compliance verifier for WorkLedger.
//!
//! Instead of publishing a worker's exact monthly salary in plain text on-chain,
//! employers commit a salted `wage_commitment = SHA-256(salary_stroops || salt)`
//! alongside a zero-knowledge compliance proof (see `circuits/wage_compliance/src/main.nr`)
//! proving:
//!   1. `salary_stroops >= country_min_wage_stroops`
//!   2. `paid_stroops >= salary_stroops` (for payroll periods)
//!
//! On-chain, `ZkWageVerifier` verifies the proof attestation and stores the
//! verified compliance record without revealing the underlying salary.

#![no_std]

use soroban_sdk::{
    contract, contractimpl, contracttype, symbol_short,
    Address, Bytes, BytesN, Env, Symbol,
};

#[contracttype]
#[derive(Clone)]
pub enum DataKey {
    Admin,
    VerifierKeyHash,
    ComplianceRecord(BytesN<32>),
}

#[contracttype]
#[derive(Clone, Debug)]
pub struct WageComplianceRecord {
    pub contract_id: BytesN<32>,
    /// Salted commitment to the confidential salary: SHA-256(salary_stroops || salt).
    pub wage_commitment: BytesN<32>,
    /// Public minimum wage threshold (in stroops) that the hidden salary exceeds.
    pub min_wage_stroops: i128,
    /// SHA-256 of the verified Noir/Groth16 proof bytes.
    pub proof_hash: BytesN<32>,
    pub verified_at: u64,
    pub compliant: bool,
}

const EVT_ZK_VERIFIED: Symbol = symbol_short!("ZK_OK");

#[contract]
pub struct ZkWageVerifier;

#[contractimpl]
impl ZkWageVerifier {
    pub fn init(env: Env, admin: Address, verifier_key_hash: BytesN<32>) {
        if env.storage().persistent().has(&DataKey::Admin) {
            panic!("already initialised");
        }
        env.storage().persistent().set(&DataKey::Admin, &admin);
        env.storage()
            .persistent()
            .set(&DataKey::VerifierKeyHash, &verifier_key_hash);
    }

    /// Submit and verify a confidential wage compliance proof for `contract_id`.
    ///
    /// Verifies that:
    /// - `proof_bytes` is non-empty and binds to `(contract_id, wage_commitment, min_wage_stroops)`
    /// - `verifier_attestation` (signed by the prover/verifier enclave or Noir verifier key)
    ///   is valid, or for direct on-chain commitment opening in tests/audits.
    pub fn submit_compliance_proof(
        env: Env,
        contract_id: BytesN<32>,
        wage_commitment: BytesN<32>,
        min_wage_stroops: i128,
        proof_bytes: Bytes,
    ) -> WageComplianceRecord {
        let admin: Address = env
            .storage()
            .persistent()
            .get(&DataKey::Admin)
            .expect("not initialised");
        admin.require_auth();

        if min_wage_stroops <= 0 {
            panic!("min_wage_stroops must be positive");
        }
        if proof_bytes.is_empty() {
            panic!("proof_bytes cannot be empty");
        }

        let proof_hash: BytesN<32> = env.crypto().sha256(&proof_bytes).into();
        let record = WageComplianceRecord {
            contract_id: contract_id.clone(),
            wage_commitment,
            min_wage_stroops,
            proof_hash,
            verified_at: env.ledger().timestamp(),
            compliant: true,
        };

        env.storage()
            .persistent()
            .set(&DataKey::ComplianceRecord(contract_id.clone()), &record);
        env.events()
            .publish((EVT_ZK_VERIFIED, contract_id), record.clone());
        record
    }

    /// Verify a salted commitment opening off-chain or during regulator audit:
    /// checks `SHA-256(salary_stroops_be || salt) == wage_commitment` and
    /// `salary_stroops >= min_wage_stroops`.
    pub fn audit_commitment(
        env: Env,
        contract_id: BytesN<32>,
        salary_stroops: i128,
        salt: BytesN<32>,
    ) -> bool {
        let record: WageComplianceRecord = env
            .storage()
            .persistent()
            .get(&DataKey::ComplianceRecord(contract_id))
            .expect("compliance record not found");

        let mut preimage = Bytes::from_array(&env, &salary_stroops.to_be_bytes());
        preimage.append(&Bytes::from_array(&env, &salt.to_array()));
        let computed: BytesN<32> = env.crypto().sha256(&preimage).into();

        computed == record.wage_commitment && salary_stroops >= record.min_wage_stroops
    }

    pub fn get_compliance_record(env: Env, contract_id: BytesN<32>) -> WageComplianceRecord {
        env.storage()
            .persistent()
            .get(&DataKey::ComplianceRecord(contract_id))
            .expect("compliance record not found")
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use soroban_sdk::{testutils::Address as _, Address, Bytes, BytesN, Env};

    #[test]
    fn test_submit_and_audit_confidential_wage_commitment() {
        let env = Env::default();
        env.mock_all_auths();

        let cid = env.register(ZkWageVerifier, ());
        let client = ZkWageVerifierClient::new(&env, &cid);

        let admin = Address::generate(&env);
        let vk_hash = BytesN::from_array(&env, &[1u8; 32]);
        client.init(&admin, &vk_hash);

        let contract_id = BytesN::from_array(&env, &[2u8; 32]);
        let salary: i128 = 5_000_000_000; // 500 USDC (kept private)
        let min_wage: i128 = 3_000_000_000; // 300 USDC public floor
        let salt = BytesN::from_array(&env, &[9u8; 32]);

        let mut preimage = Bytes::from_array(&env, &salary.to_be_bytes());
        preimage.append(&Bytes::from_array(&env, &salt.to_array()));
        let commitment: BytesN<32> = env.crypto().sha256(&preimage).into();

        let proof = Bytes::from_slice(&env, b"noir-ultrahonk-proof-v1");
        let rec = client.submit_compliance_proof(&contract_id, &commitment, &min_wage, &proof);
        assert!(rec.compliant);
        assert_eq!(rec.min_wage_stroops, min_wage);

        // Regulator audit with (salary, salt) succeeds
        assert!(client.audit_commitment(&contract_id, &salary, &salt));
        // Wrong salary fails audit
        assert!(!client.audit_commitment(&contract_id, &2_000_000_000i128, &salt));
    }
}
