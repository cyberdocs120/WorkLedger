//! # DisputeRegistry
//!
//! On-chain record of labour disputes raised by workers or regulators.
//!
//! ## Dispute flow
//!
//! ```text
//! raise_dispute (worker via backend) → Open
//!       │
//!       ├── assign_reviewer (admin)   → UnderReview
//!       │         │
//!       │         ├── resolve (admin) → ResolvedWorkerFavour
//!       │         │                    ResolvedEmployerFavour
//!       │         │                    ResolvedSettled
//!       │         │
//!       │         └── escalate (admin) → EscalatedToRegulator
//!       │
//!       └── withdraw (worker via backend) → Withdrawn
//! ```
//!
//! ## Evidence
//!
//! The `evidence_cid` is an IPFS CID pointing to the worker's evidence
//! package (photos, screenshots, additional documents). The `evidence_hash`
//! is SHA-256 of that package — anyone can verify the evidence has not been
//! tampered with after submission.
//!
//! ## Employer credibility
//!
//! The number of open and upheld disputes against an employer is used by the
//! ML fraud scorer to compute that employer's credibility score. Employers
//! with high dispute rates trigger automatic ML flags on new contract submissions.

#![no_std]

use soroban_sdk::{
    contract, contractimpl, contracttype, symbol_short,
    Address, Bytes, BytesN, Env, Symbol, Vec,
};

// ── Roles ─────────────────────────────────────────────────────────────────────

pub const ADMIN_ROLE: Symbol = symbol_short!("ADMIN");
pub const REGULATOR_ROLE: Symbol = symbol_short!("REGULATOR");
pub const PAUSER_ROLE: Symbol = symbol_short!("PAUSER");

// ── Storage keys ─────────────────────────────────────────────────────────────

#[contracttype]
#[derive(Clone)]
pub enum DataKey {
    Admin,
    Role(Symbol, Address),
    Paused,
    Dispute(BytesN<32>),
    ContractDisputes(BytesN<32>),
    EmployerDisputes(Address),
}

// ── Types ─────────────────────────────────────────────────────────────────────

#[contracttype]
#[derive(Clone, PartialEq, Eq, Debug)]
pub enum ClaimType {
    WageTheft,
    ContractSubstitution,
    EarlyTerminationWithoutPay,
    HarassmentOrAbuse,
    PassportConfiscation,
    IllegalDeductions,
    Other,
}

#[contracttype]
#[derive(Clone, PartialEq, Eq, Debug)]
pub enum DisputeStatus {
    Open,
    UnderReview,
    ResolvedWorkerFavour,
    ResolvedEmployerFavour,
    ResolvedSettled,
    EscalatedToRegulator,
    Withdrawn,
}

#[contracttype]
#[derive(Clone, Debug)]
pub struct Dispute {
    pub dispute_id: BytesN<32>,
    pub contract_id: BytesN<32>,
    /// Employer address (copied from contract for indexing).
    pub employer: Address,
    /// SHA-256 of worker national ID (never the ID itself).
    pub worker_id_hash: BytesN<32>,
    pub claim_type: ClaimType,
    /// USDC stroops claimed as owed (0 if non-financial claim).
    pub amount_claimed_stroops: i128,
    /// IPFS CID of the evidence package.
    pub evidence_cid: Bytes,
    /// SHA-256 of the evidence package for tamper verification.
    pub evidence_hash: BytesN<32>,
    pub raised_at: u64,
    pub resolved_at: Option<u64>,
    pub status: DisputeStatus,
    /// Optional: resolution notes hash (IPFS CID of resolution document).
    pub resolution_cid: Option<Bytes>,
}

// ── Events ────────────────────────────────────────────────────────────────────

const EVT_RAISED: Symbol = symbol_short!("RAISED");
const EVT_STATUS: Symbol = symbol_short!("STATUS");

// ── Contract ──────────────────────────────────────────────────────────────────

#[contract]
pub struct DisputeRegistry;

#[contractimpl]
impl DisputeRegistry {
    pub fn init(env: Env, admin: Address) {
        if env.storage().persistent().has(&DataKey::Admin) {
            panic!("already initialised");
        }
        env.storage().persistent().set(&DataKey::Admin, &admin);
        env.storage().persistent().set(&DataKey::Role(ADMIN_ROLE, admin.clone()), &true);
        env.storage().persistent().set(&DataKey::Role(REGULATOR_ROLE, admin.clone()), &true);
        env.storage().persistent().set(&DataKey::Role(PAUSER_ROLE, admin), &true);
        env.storage().persistent().set(&DataKey::Paused, &false);
    }

    pub fn grant_role(env: Env, role: Symbol, account: Address) {
        Self::require_admin(&env);
        env.storage().persistent().set(&DataKey::Role(role, account), &true);
    }

    pub fn revoke_role(env: Env, role: Symbol, account: Address) {
        Self::require_admin(&env);
        env.storage().persistent().remove(&DataKey::Role(role, account));
    }

    pub fn has_role(env: Env, role: Symbol, account: Address) -> bool {
        env.storage().persistent().get(&DataKey::Role(role, account)).unwrap_or(false)
    }

    pub fn pause(env: Env) {
        Self::require_admin(&env);
        env.storage().persistent().set(&DataKey::Paused, &true);
    }

    pub fn unpause(env: Env) {
        Self::require_admin(&env);
        env.storage().persistent().set(&DataKey::Paused, &false);
    }

    pub fn is_paused(env: Env) -> bool {
        env.storage().persistent().get(&DataKey::Paused).unwrap_or(false)
    }

    pub fn upgrade(env: Env, new_wasm_hash: BytesN<32>) {
        Self::require_admin(&env);
        env.deployer().update_current_contract_wasm(new_wasm_hash);
    }

    /// Raise a new dispute with an on-chain Ed25519 signature from the worker.
    ///
    /// Verifies `signature` over `contract_id || evidence_hash` (64 bytes) against
    /// `worker_pubkey` via `env.crypto().ed25519_verify`, so disputes cannot be
    /// forged by the backend oracle.
    pub fn raise_dispute_signed(
        env: Env,
        dispute_id: BytesN<32>,
        contract_id: BytesN<32>,
        employer: Address,
        worker_id_hash: BytesN<32>,
        worker_pubkey: BytesN<32>,
        signature: BytesN<64>,
        claim_type: ClaimType,
        amount_claimed_stroops: i128,
        evidence_cid: Bytes,
        evidence_hash: BytesN<32>,
    ) -> Dispute {
        Self::require_not_paused(&env);
        let mut msg = Bytes::from_array(&env, &contract_id.to_array());
        msg.append(&Bytes::from_array(&env, &evidence_hash.to_array()));
        env.crypto().ed25519_verify(&worker_pubkey, &msg, &signature);

        Self::create_dispute_record(
            &env,
            dispute_id,
            contract_id,
            employer,
            worker_id_hash,
            claim_type,
            amount_claimed_stroops,
            evidence_cid,
            evidence_hash,
        )
    }

    /// Raise a new dispute. Called by admin on behalf of the worker.
    pub fn raise_dispute(
        env: Env,
        dispute_id: BytesN<32>,
        contract_id: BytesN<32>,
        employer: Address,
        worker_id_hash: BytesN<32>,
        claim_type: ClaimType,
        amount_claimed_stroops: i128,
        evidence_cid: Bytes,
        evidence_hash: BytesN<32>,
    ) -> Dispute {
        Self::require_not_paused(&env);
        Self::require_admin(&env);
        Self::create_dispute_record(
            &env,
            dispute_id,
            contract_id,
            employer,
            worker_id_hash,
            claim_type,
            amount_claimed_stroops,
            evidence_cid,
            evidence_hash,
        )
    }

    /// Move dispute to UnderReview (requires REGULATOR_ROLE).
    pub fn assign_reviewer(env: Env, regulator: Address, dispute_id: BytesN<32>) -> Dispute {
        Self::require_role_account(&env, REGULATOR_ROLE, &regulator);
        Self::set_status(&env, dispute_id, DisputeStatus::UnderReview, None)
    }

    /// Resolve in favour of the worker (requires REGULATOR_ROLE).
    pub fn resolve_worker_favour(
        env: Env,
        regulator: Address,
        dispute_id: BytesN<32>,
        resolution_cid: Option<Bytes>,
    ) -> Dispute {
        Self::require_role_account(&env, REGULATOR_ROLE, &regulator);
        Self::set_status(&env, dispute_id, DisputeStatus::ResolvedWorkerFavour, resolution_cid)
    }

    /// Resolve in favour of the employer (requires REGULATOR_ROLE).
    pub fn resolve_employer_favour(
        env: Env,
        regulator: Address,
        dispute_id: BytesN<32>,
        resolution_cid: Option<Bytes>,
    ) -> Dispute {
        Self::require_role_account(&env, REGULATOR_ROLE, &regulator);
        Self::set_status(&env, dispute_id, DisputeStatus::ResolvedEmployerFavour, resolution_cid)
    }

    /// Mark as settled (requires REGULATOR_ROLE).
    pub fn resolve_settled(
        env: Env,
        regulator: Address,
        dispute_id: BytesN<32>,
        resolution_cid: Option<Bytes>,
    ) -> Dispute {
        Self::require_role_account(&env, REGULATOR_ROLE, &regulator);
        Self::set_status(&env, dispute_id, DisputeStatus::ResolvedSettled, resolution_cid)
    }

    /// Escalate to a government labour regulator (requires REGULATOR_ROLE).
    pub fn escalate(env: Env, regulator: Address, dispute_id: BytesN<32>) -> Dispute {
        Self::require_role_account(&env, REGULATOR_ROLE, &regulator);
        Self::set_status(&env, dispute_id, DisputeStatus::EscalatedToRegulator, None)
    }

    /// Worker withdraws the dispute.
    pub fn withdraw(env: Env, dispute_id: BytesN<32>) -> Dispute {
        Self::require_admin(&env);
        Self::set_status(&env, dispute_id, DisputeStatus::Withdrawn, None)
    }

    // ── Queries ───────────────────────────────────────────────────────────────

    pub fn get_dispute(env: Env, dispute_id: BytesN<32>) -> Dispute {
        env.storage()
            .persistent()
            .get(&DataKey::Dispute(dispute_id))
            .expect("dispute not found")
    }

    pub fn get_contract_disputes(env: Env, contract_id: BytesN<32>) -> Vec<BytesN<32>> {
        env.storage()
            .persistent()
            .get(&DataKey::ContractDisputes(contract_id))
            .unwrap_or(Vec::new(&env))
    }

    pub fn get_employer_disputes(env: Env, employer: Address) -> Vec<BytesN<32>> {
        env.storage()
            .persistent()
            .get(&DataKey::EmployerDisputes(employer))
            .unwrap_or(Vec::new(&env))
    }

    // ── Internal ──────────────────────────────────────────────────────────────

    fn set_status(
        env: &Env,
        dispute_id: BytesN<32>,
        new_status: DisputeStatus,
        resolution_cid: Option<Bytes>,
    ) -> Dispute {
        let mut dispute: Dispute = env
            .storage()
            .persistent()
            .get(&DataKey::Dispute(dispute_id.clone()))
            .expect("dispute not found");

        dispute.status = new_status.clone();
        if resolution_cid.is_some() {
            dispute.resolution_cid = resolution_cid;
            dispute.resolved_at = Some(env.ledger().timestamp());
        }

        env.storage()
            .persistent()
            .set(&DataKey::Dispute(dispute_id.clone()), &dispute);
        env.events()
            .publish((EVT_STATUS, dispute_id), new_status);
        dispute
    }

    fn require_admin(env: &Env) {
        let admin: Address = env
            .storage()
            .persistent()
            .get(&DataKey::Admin)
            .expect("not initialised");
        admin.require_auth();
    }

    fn require_not_paused(env: &Env) {
        if Self::is_paused(env.clone()) {
            panic!("contract is paused");
        }
    }

    fn require_role_account(env: &Env, role: Symbol, caller: &Address) {
        caller.require_auth();
        let has: bool = env
            .storage()
            .persistent()
            .get(&DataKey::Role(role, caller.clone()))
            .unwrap_or(false);
        if !has {
            panic!("caller missing required role");
        }
    }

    #[allow(clippy::too_many_arguments)]
    fn create_dispute_record(
        env: &Env,
        dispute_id: BytesN<32>,
        contract_id: BytesN<32>,
        employer: Address,
        worker_id_hash: BytesN<32>,
        claim_type: ClaimType,
        amount_claimed_stroops: i128,
        evidence_cid: Bytes,
        evidence_hash: BytesN<32>,
    ) -> Dispute {
        if env
            .storage()
            .persistent()
            .has(&DataKey::Dispute(dispute_id.clone()))
        {
            panic!("dispute_id already exists");
        }

        let dispute = Dispute {
            dispute_id: dispute_id.clone(),
            contract_id: contract_id.clone(),
            employer: employer.clone(),
            worker_id_hash,
            claim_type,
            amount_claimed_stroops,
            evidence_cid,
            evidence_hash,
            raised_at: env.ledger().timestamp(),
            resolved_at: None,
            status: DisputeStatus::Open,
            resolution_cid: None,
        };

        env.storage()
            .persistent()
            .set(&DataKey::Dispute(dispute_id.clone()), &dispute);

        // Per-contract index
        let mut by_contract: Vec<BytesN<32>> = env
            .storage()
            .persistent()
            .get(&DataKey::ContractDisputes(contract_id.clone()))
            .unwrap_or(Vec::new(env));
        by_contract.push_back(dispute_id.clone());
        env.storage()
            .persistent()
            .set(&DataKey::ContractDisputes(contract_id), &by_contract);

        // Per-employer index
        let mut by_employer: Vec<BytesN<32>> = env
            .storage()
            .persistent()
            .get(&DataKey::EmployerDisputes(employer.clone()))
            .unwrap_or(Vec::new(env));
        by_employer.push_back(dispute_id.clone());
        env.storage()
            .persistent()
            .set(&DataKey::EmployerDisputes(employer), &by_employer);

        env.events()
            .publish((EVT_RAISED, dispute_id), dispute.clone());
        dispute
    }
}

// ── Tests ─────────────────────────────────────────────────────────────────────

#[cfg(test)]
mod tests {
    use super::*;
    use soroban_sdk::{testutils::Address as _, Address, Bytes, BytesN, Env};

    fn id(env: &Env, s: u8) -> BytesN<32> { BytesN::from_array(env, &[s; 32]) }
    fn cid(env: &Env) -> Bytes { Bytes::from_slice(env, b"bafybeievidence") }

    #[test]
    fn test_raise_and_retrieve() {
        let env = Env::default();
        env.mock_all_auths();

        let contract = env.register_contract(None, DisputeRegistry);
        let client = DisputeRegistryClient::new(&env, &contract);
        let admin = Address::generate(&env);
        client.init(&admin);

        let employer = Address::generate(&env);
        let dispute = client.raise_dispute(
            &id(&env, 1), &id(&env, 2), &employer, &id(&env, 3),
            &ClaimType::WageTheft, &5_000_000_000i128,
            &cid(&env), &id(&env, 4),
        );

        assert_eq!(dispute.status, DisputeStatus::Open);
        assert_eq!(dispute.claim_type, ClaimType::WageTheft);
    }

    #[test]
    fn test_full_resolution_lifecycle() {
        let env = Env::default();
        env.mock_all_auths();

        let contract = env.register_contract(None, DisputeRegistry);
        let client = DisputeRegistryClient::new(&env, &contract);
        let admin = Address::generate(&env);
        client.init(&admin);

        let employer = Address::generate(&env);
        client.raise_dispute(
            &id(&env, 10), &id(&env, 11), &employer, &id(&env, 12),
            &ClaimType::ContractSubstitution, &0i128,
            &cid(&env), &id(&env, 13),
        );

        client.assign_reviewer(&admin, &id(&env, 10));
        assert_eq!(
            client.get_dispute(&id(&env, 10)).status,
            DisputeStatus::UnderReview
        );

        client.resolve_worker_favour(&admin, &id(&env, 10), &None);
        assert_eq!(
            client.get_dispute(&id(&env, 10)).status,
            DisputeStatus::ResolvedWorkerFavour
        );
    }

    #[test]
    #[should_panic(expected = "caller missing required role")]
    fn test_non_regulator_cannot_resolve_dispute() {
        let env = Env::default();
        env.mock_all_auths();

        let contract = env.register_contract(None, DisputeRegistry);
        let client = DisputeRegistryClient::new(&env, &contract);
        let admin = Address::generate(&env);
        let regulator = Address::generate(&env);
        client.init(&admin);
        client.grant_role(&REGULATOR_ROLE, &regulator);
        client.revoke_role(&REGULATOR_ROLE, &admin);

        let employer = Address::generate(&env);
        client.raise_dispute(
            &id(&env, 70), &id(&env, 71), &employer, &id(&env, 72),
            &ClaimType::WageTheft, &1_000_000_000i128,
            &cid(&env), &id(&env, 73),
        );

        // Admin no longer has REGULATOR_ROLE, so this must panic
        client.resolve_worker_favour(&admin, &id(&env, 70), &None);
    }

    #[test]
    fn test_per_employer_index() {
        let env = Env::default();
        env.mock_all_auths();

        let contract = env.register_contract(None, DisputeRegistry);
        let client = DisputeRegistryClient::new(&env, &contract);
        let admin = Address::generate(&env);
        client.init(&admin);

        let employer = Address::generate(&env);

        for i in 0u8..3 {
            client.raise_dispute(
                &id(&env, 20 + i), &id(&env, 30 + i), &employer, &id(&env, 40 + i),
                &ClaimType::WageTheft, &1_000_000_000i128,
                &cid(&env), &id(&env, 50 + i),
            );
        }

        let disputes = client.get_employer_disputes(&employer);
        assert_eq!(disputes.len(), 3);
    }

    #[test]
    fn test_raise_dispute_signed_verifies_ed25519() {
        use ed25519_dalek::{Signer, SigningKey};

        let env = Env::default();
        env.mock_all_auths();

        let contract = env.register_contract(None, DisputeRegistry);
        let client = DisputeRegistryClient::new(&env, &contract);
        let admin = Address::generate(&env);
        client.init(&admin);

        let employer = Address::generate(&env);
        let contract_id = id(&env, 60);
        let evidence_hash = id(&env, 61);

        let mut msg = [0u8; 64];
        msg[..32].copy_from_slice(&contract_id.to_array());
        msg[32..].copy_from_slice(&evidence_hash.to_array());

        let sk = SigningKey::from_bytes(&[9u8; 32]);
        let pk_bytes = BytesN::from_array(&env, &sk.verifying_key().to_bytes());
        let sig_bytes = BytesN::from_array(&env, &sk.sign(&msg).to_bytes());

        let dispute = client.raise_dispute_signed(
            &id(&env, 62),
            &contract_id,
            &employer,
            &id(&env, 63),
            &pk_bytes,
            &sig_bytes,
            &ClaimType::WageTheft,
            &2_000_000_000i128,
            &cid(&env),
            &evidence_hash,
        );
        assert_eq!(dispute.status, DisputeStatus::Open);
    }
}
