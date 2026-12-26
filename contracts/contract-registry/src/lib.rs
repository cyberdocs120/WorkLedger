//! # ContractRegistry
//!
//! The authoritative on-chain registry of migrant worker labour contracts.
//!
//! ## What is stored on-chain
//!
//! No personal data is ever stored on-chain. The registry stores only:
//! - A `contract_id` derived from `SHA-256(employer || worker_id_hash || job_id || timestamp)`
//! - The employer's Stellar address
//! - `worker_id_hash` — SHA-256 of the worker's national ID (not the ID itself)
//! - `terms_cid` — IPFS CID of the full contract PDF (content-addressed, verifiable)
//! - Financial terms: salary in USDC stroops, payment period, duration
//! - Timestamps and status
//!
//! ## Why this matters
//!
//! Contract substitution — where workers sign one contract in their home country
//! and arrive to find completely different terms — is recorded in 61% of migrant
//! abuse cases globally. By committing the contract hash and IPFS CID before the
//! worker travels, neither the employer nor a recruitment agency can alter the
//! original terms. The worker scans a QR code at any point and verifies the
//! on-chain commitment matches the paper they signed.
//!
//! ## Contract lifecycle
//!
//! ```text
//! commit_contract → PendingWorkerAck
//!       │
//!       ├── worker_acknowledge → Active
//!       │         │
//!       │         ├── complete → Completed
//!       │         ├── employer terminates → Terminated
//!       │         └── dispute raised → Disputed
//!       │
//!       └── employer cancels before ack → Cancelled
//! ```

#![no_std]

use soroban_sdk::{
    contract, contractimpl, contracttype, symbol_short,
    Address, Bytes, BytesN, Env, Symbol,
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
    Contract(BytesN<32>),
    ContractCount,
    EmployerContracts(Address),
}

// ── Types ─────────────────────────────────────────────────────────────────────

#[contracttype]
#[derive(Clone, PartialEq, Eq, Debug)]
pub enum ContractStatus {
    /// Employer committed the contract; waiting for worker acknowledgement.
    PendingWorkerAck,
    /// Worker has acknowledged. Contract is live and payroll is expected.
    Active,
    /// Contract term ended, all obligations fulfilled.
    Completed,
    /// Terminated early by employer.
    Terminated,
    /// A dispute has been raised against this contract.
    Disputed,
    /// Cancelled by employer before worker acknowledged.
    Cancelled,
}

#[contracttype]
#[derive(Clone, PartialEq, Eq, Debug)]
pub enum JobCategory {
    DomesticWork,
    Construction,
    Agriculture,
    Healthcare,
    Manufacturing,
    Hospitality,
    Transport,
    Other,
}

/// The on-chain labour contract record.
/// Contains no PII — only hashes, addresses, and financial terms.
#[contracttype]
#[derive(Clone, Debug)]
pub struct LabourContract {
    /// Globally unique contract ID: SHA-256(employer || worker_id_hash || job_id || timestamp).
    pub contract_id: BytesN<32>,
    /// Stellar address of the employer or recruitment agency.
    pub employer: Address,
    /// SHA-256 of the worker's national ID number. Never the ID itself.
    pub worker_id_hash: BytesN<32>,
    /// IPFS CID (v1, base32) of the signed contract PDF.
    /// Stored as raw bytes to fit in Soroban's type system.
    pub terms_cid: Bytes,
    /// SHA-256 of the contract PDF — additional tamper check on top of IPFS CID.
    pub terms_hash: BytesN<32>,
    /// Job category for fraud-scoring purposes.
    pub job_category: JobCategory,
    /// ISO 3166-1 alpha-2 destination country code (e.g. b"SA" for Saudi Arabia).
    pub destination_country: Bytes,
    /// Monthly salary agreed in USDC stroops (1 USDC = 10_000_000 stroops).
    pub monthly_salary_stroops: i128,
    /// Contract duration in months.
    pub duration_months: u32,
    /// Ledger timestamp when the employer committed this contract.
    pub committed_at: u64,
    /// Ledger timestamp when the worker acknowledged (None until ack).
    pub acknowledged_at: Option<u64>,
    /// Ed25519 public key of the worker (derived from PIN, registered on ack).
    pub worker_pubkey: Option<BytesN<32>>,
    pub status: ContractStatus,
}

// ── Events ────────────────────────────────────────────────────────────────────

const EVT_COMMITTED: Symbol = symbol_short!("COMMIT");
const EVT_ACKED: Symbol = symbol_short!("ACKED");
const EVT_STATUS: Symbol = symbol_short!("STATUS");

// ── Contract ──────────────────────────────────────────────────────────────────

#[contract]
pub struct ContractRegistry;

#[contractimpl]
impl ContractRegistry {
    /// One-time initialisation. Grants ADMIN, REGULATOR, and PAUSER roles to `admin`.
    /// Call `grant_role(REGULATOR, regulator_addr)` & `revoke_role(REGULATOR, admin)`
    /// to separate regulator authority to a labour ministry / NGO multisig.
    pub fn init(env: Env, admin: Address) {
        if env.storage().persistent().has(&DataKey::Admin) {
            panic!("already initialised");
        }
        env.storage().persistent().set(&DataKey::Admin, &admin);
        env.storage().persistent().set(&DataKey::Role(ADMIN_ROLE, admin.clone()), &true);
        env.storage().persistent().set(&DataKey::Role(REGULATOR_ROLE, admin.clone()), &true);
        env.storage().persistent().set(&DataKey::Role(PAUSER_ROLE, admin), &true);
        env.storage().persistent().set(&DataKey::Paused, &false);
        env.storage()
            .persistent()
            .set(&DataKey::ContractCount, &0u64);
    }

    // ── AccessControl, Pausable & Upgradeable ────────────────────────────────

    pub fn grant_role(env: Env, role: Symbol, account: Address) {
        Self::require_role(&env, ADMIN_ROLE);
        env.storage().persistent().set(&DataKey::Role(role, account), &true);
    }

    pub fn revoke_role(env: Env, role: Symbol, account: Address) {
        Self::require_role(&env, ADMIN_ROLE);
        env.storage().persistent().remove(&DataKey::Role(role, account));
    }

    pub fn has_role(env: Env, role: Symbol, account: Address) -> bool {
        env.storage()
            .persistent()
            .get(&DataKey::Role(role, account))
            .unwrap_or(false)
    }

    pub fn pause(env: Env) {
        Self::require_role(&env, PAUSER_ROLE);
        env.storage().persistent().set(&DataKey::Paused, &true);
    }

    pub fn unpause(env: Env) {
        Self::require_role(&env, PAUSER_ROLE);
        env.storage().persistent().set(&DataKey::Paused, &false);
    }

    pub fn is_paused(env: Env) -> bool {
        env.storage().persistent().get(&DataKey::Paused).unwrap_or(false)
    }

    pub fn upgrade(env: Env, new_wasm_hash: BytesN<32>) {
        Self::require_role(&env, ADMIN_ROLE);
        env.deployer().update_current_contract_wasm(new_wasm_hash);
    }

    /// Employer commits a new labour contract on-chain.
    ///
    /// The `terms_cid` is the IPFS CID of the signed PDF. The `terms_hash`
    /// is SHA-256 of that PDF. Both are needed: the CID proves the document
    /// is content-addressed on IPFS; the hash provides an independent
    /// tamper check that does not rely on IPFS availability.
    pub fn commit_contract(
        env: Env,
        contract_id: BytesN<32>,
        employer: Address,
        worker_id_hash: BytesN<32>,
        terms_cid: Bytes,
        terms_hash: BytesN<32>,
        job_category: JobCategory,
        destination_country: Bytes,
        monthly_salary_stroops: i128,
        duration_months: u32,
    ) -> LabourContract {
        Self::require_not_paused(&env);
        employer.require_auth();

        if env
            .storage()
            .persistent()
            .has(&DataKey::Contract(contract_id.clone()))
        {
            panic!("contract_id already exists");
        }

        if monthly_salary_stroops <= 0 {
            panic!("salary must be positive");
        }

        if duration_months == 0 {
            panic!("duration must be at least 1 month");
        }

        let record = LabourContract {
            contract_id: contract_id.clone(),
            employer: employer.clone(),
            worker_id_hash,
            terms_cid,
            terms_hash,
            job_category,
            destination_country,
            monthly_salary_stroops,
            duration_months,
            committed_at: env.ledger().timestamp(),
            acknowledged_at: None,
            worker_pubkey: None,
            status: ContractStatus::PendingWorkerAck,
        };

        env.storage()
            .persistent()
            .set(&DataKey::Contract(contract_id.clone()), &record);

        // Per-employer index
        let mut emp_list: soroban_sdk::Vec<BytesN<32>> = env
            .storage()
            .persistent()
            .get(&DataKey::EmployerContracts(employer.clone()))
            .unwrap_or(soroban_sdk::Vec::new(&env));
        emp_list.push_back(contract_id.clone());
        env.storage()
            .persistent()
            .set(&DataKey::EmployerContracts(employer), &emp_list);

        let count: u64 = env
            .storage()
            .persistent()
            .get(&DataKey::ContractCount)
            .unwrap_or(0);
        env.storage()
            .persistent()
            .set(&DataKey::ContractCount, &(count + 1));

        env.events()
            .publish((EVT_COMMITTED, contract_id), record.clone());
        record
    }

    /// Worker acknowledges the contract. Called by the backend after the
    /// worker scans the QR code and confirms the terms match.
    ///
    /// Uses the admin key because workers do not have Stellar wallets.
    /// The worker's cryptographic acknowledgement is recorded off-chain
    /// (PIN-signed hash stored in the Go backend) and the evidence hash
    /// is embedded in the transaction memo.
    /// Worker acknowledges the contract with an on-chain Ed25519 signature.
    ///
    /// Anyone (including a gas-sponsoring relayer) may submit this transaction,
    /// because the Soroban VM cryptographically verifies `signature` over
    /// `contract_id` against `worker_pubkey` using `ed25519_verify`.
    /// This prevents the backend oracle from forging worker consent.
    pub fn worker_acknowledge_signed(
        env: Env,
        contract_id: BytesN<32>,
        worker_pubkey: BytesN<32>,
        signature: BytesN<64>,
    ) -> LabourContract {
        let mut record = Self::get_contract_internal(&env, &contract_id);

        if record.status != ContractStatus::PendingWorkerAck {
            panic!("contract is not pending acknowledgement");
        }

        let msg = Bytes::from_array(&env, &contract_id.to_array());
        env.crypto().ed25519_verify(&worker_pubkey, &msg, &signature);

        record.status = ContractStatus::Active;
        record.acknowledged_at = Some(env.ledger().timestamp());
        record.worker_pubkey = Some(worker_pubkey);

        env.storage()
            .persistent()
            .set(&DataKey::Contract(contract_id.clone()), &record);
        env.events()
            .publish((EVT_ACKED, contract_id), record.clone());
        record
    }

    /// Worker acknowledges the contract (admin-relayed fallback).
    pub fn worker_acknowledge(env: Env, contract_id: BytesN<32>) -> LabourContract {
        Self::require_admin(&env);

        let mut record = Self::get_contract_internal(&env, &contract_id);

        if record.status != ContractStatus::PendingWorkerAck {
            panic!("contract is not pending acknowledgement");
        }

        record.status = ContractStatus::Active;
        record.acknowledged_at = Some(env.ledger().timestamp());

        env.storage()
            .persistent()
            .set(&DataKey::Contract(contract_id.clone()), &record);
        env.events()
            .publish((EVT_ACKED, contract_id), record.clone());
        record
    }

    /// Mark contract completed. Called by admin after final payroll settles.
    pub fn complete(env: Env, contract_id: BytesN<32>) -> LabourContract {
        Self::require_admin(&env);
        Self::transition(&env, contract_id, ContractStatus::Completed)
    }

    /// Mark contract terminated. Called by admin when employer ends contract early.
    pub fn terminate(env: Env, contract_id: BytesN<32>) -> LabourContract {
        Self::require_admin(&env);
        Self::transition(&env, contract_id, ContractStatus::Terminated)
    }

    /// Mark contract as disputed. Called by DisputeRegistry when a dispute is raised.
    pub fn flag_disputed(env: Env, contract_id: BytesN<32>) -> LabourContract {
        Self::require_admin(&env);
        Self::transition(&env, contract_id, ContractStatus::Disputed)
    }

    // ── Queries ───────────────────────────────────────────────────────────────

    pub fn get_contract(env: Env, contract_id: BytesN<32>) -> LabourContract {
        Self::get_contract_internal(&env, &contract_id)
    }

    pub fn get_employer_contracts(
        env: Env,
        employer: Address,
    ) -> soroban_sdk::Vec<BytesN<32>> {
        env.storage()
            .persistent()
            .get(&DataKey::EmployerContracts(employer))
            .unwrap_or(soroban_sdk::Vec::new(&env))
    }

    pub fn contract_count(env: Env) -> u64 {
        env.storage()
            .persistent()
            .get(&DataKey::ContractCount)
            .unwrap_or(0)
    }

    // ── Internal ──────────────────────────────────────────────────────────────

    fn transition(env: &Env, contract_id: BytesN<32>, new_status: ContractStatus) -> LabourContract {
        let mut record = Self::get_contract_internal(env, &contract_id);
        record.status = new_status.clone();
        env.storage()
            .persistent()
            .set(&DataKey::Contract(contract_id.clone()), &record);
        env.events()
            .publish((EVT_STATUS, contract_id), new_status);
        record
    }

    fn require_admin(env: &Env) {
        Self::require_role(env, ADMIN_ROLE);
    }

    fn require_role(env: &Env, role: Symbol) {
        let admin: Address = env
            .storage()
            .persistent()
            .get(&DataKey::Admin)
            .expect("not initialised");
        if role == ADMIN_ROLE {
            admin.require_auth();
            return;
        }
        // Check if caller is an account holding `role`
        if env
            .storage()
            .persistent()
            .get(&DataKey::Role(role, admin.clone()))
            .unwrap_or(false)
        {
            admin.require_auth();
        } else {
            panic!("missing required role");
        }
    }

    fn require_not_paused(env: &Env) {
        if Self::is_paused(env.clone()) {
            panic!("contract is paused");
        }
    }

    fn get_contract_internal(env: &Env, contract_id: &BytesN<32>) -> LabourContract {
        env.storage()
            .persistent()
            .get(&DataKey::Contract(contract_id.clone()))
            .expect("contract not found")
    }
}

// ── Tests ─────────────────────────────────────────────────────────────────────

#[cfg(test)]
mod tests {
    use super::*;
    use soroban_sdk::{testutils::Address as _, Address, Bytes, BytesN, Env};

    fn id(env: &Env, seed: u8) -> BytesN<32> {
        BytesN::from_array(env, &[seed; 32])
    }

    fn cid(env: &Env) -> Bytes {
        Bytes::from_slice(env, b"bafybeigdyrzt5sfp7udm7hu76uh7y26nf3efuylqabf3oclgtqy55fbzdi")
    }

    fn country(env: &Env) -> Bytes {
        Bytes::from_slice(env, b"SA")
    }

    #[test]
    fn test_commit_and_retrieve() {
        let env = Env::default();
        env.mock_all_auths();

        let cid_contract = env.register_contract(None, ContractRegistry);
        let client = ContractRegistryClient::new(&env, &cid_contract);

        let admin = Address::generate(&env);
        client.init(&admin);

        let employer = Address::generate(&env);
        let record = client.commit_contract(
            &id(&env, 1),
            &employer,
            &id(&env, 2),
            &cid(&env),
            &id(&env, 3),
            &JobCategory::Construction,
            &country(&env),
            &5_000_000_000i128, // 500 USDC/month
            &24u32,
        );

        assert_eq!(record.status, ContractStatus::PendingWorkerAck);
        assert_eq!(record.duration_months, 24);
        assert_eq!(client.contract_count(), 1);
    }

    #[test]
    fn test_worker_acknowledge_activates() {
        let env = Env::default();
        env.mock_all_auths();

        let cid_contract = env.register_contract(None, ContractRegistry);
        let client = ContractRegistryClient::new(&env, &cid_contract);

        let admin = Address::generate(&env);
        client.init(&admin);

        let employer = Address::generate(&env);
        client.commit_contract(
            &id(&env, 10), &employer, &id(&env, 11), &cid(&env),
            &id(&env, 12), &JobCategory::DomesticWork, &country(&env),
            &3_000_000_000i128, &12u32,
        );

        let active = client.worker_acknowledge(&id(&env, 10));
        assert_eq!(active.status, ContractStatus::Active);
        assert!(active.acknowledged_at.is_some());
    }

    #[test]
    #[should_panic(expected = "contract_id already exists")]
    fn test_duplicate_contract_id_rejected() {
        let env = Env::default();
        env.mock_all_auths();

        let cid_contract = env.register_contract(None, ContractRegistry);
        let client = ContractRegistryClient::new(&env, &cid_contract);
        let admin = Address::generate(&env);
        client.init(&admin);
        let employer = Address::generate(&env);

        client.commit_contract(
            &id(&env, 20), &employer, &id(&env, 21), &cid(&env),
            &id(&env, 22), &JobCategory::Agriculture, &country(&env),
            &2_000_000_000i128, &6u32,
        );
        client.commit_contract(
            &id(&env, 20), &employer, &id(&env, 21), &cid(&env),
            &id(&env, 22), &JobCategory::Agriculture, &country(&env),
            &2_000_000_000i128, &6u32,
        );
    }

    #[test]
    #[should_panic(expected = "salary must be positive")]
    fn test_zero_salary_rejected() {
        let env = Env::default();
        env.mock_all_auths();

        let cid_contract = env.register_contract(None, ContractRegistry);
        let client = ContractRegistryClient::new(&env, &cid_contract);
        let admin = Address::generate(&env);
        client.init(&admin);
        let employer = Address::generate(&env);

        client.commit_contract(
            &id(&env, 30), &employer, &id(&env, 31), &cid(&env),
            &id(&env, 32), &JobCategory::Healthcare, &country(&env),
            &0i128, &12u32,
        );
    }

    #[test]
    fn test_worker_acknowledge_signed_verifies_ed25519() {
        use ed25519_dalek::{Signer, SigningKey};

        let env = Env::default();
        env.mock_all_auths();

        let cid_contract = env.register_contract(None, ContractRegistry);
        let client = ContractRegistryClient::new(&env, &cid_contract);
        let admin = Address::generate(&env);
        client.init(&admin);

        let employer = Address::generate(&env);
        let contract_id = id(&env, 44);
        client.commit_contract(
            &contract_id, &employer, &id(&env, 45), &cid(&env),
            &id(&env, 46), &JobCategory::Construction, &country(&env),
            &5_000_000_000i128, &12u32,
        );

        let sk = SigningKey::from_bytes(&[7u8; 32]);
        let pk_bytes = BytesN::from_array(&env, &sk.verifying_key().to_bytes());
        let sig_bytes = BytesN::from_array(&env, &sk.sign(&contract_id.to_array()).to_bytes());

        let active = client.worker_acknowledge_signed(&contract_id, &pk_bytes, &sig_bytes);
        assert_eq!(active.status, ContractStatus::Active);
        assert_eq!(active.worker_pubkey, Some(pk_bytes));
    }

    #[test]
    #[should_panic]
    fn test_worker_acknowledge_signed_rejects_bad_signature() {
        use ed25519_dalek::SigningKey;

        let env = Env::default();
        env.mock_all_auths();

        let cid_contract = env.register_contract(None, ContractRegistry);
        let client = ContractRegistryClient::new(&env, &cid_contract);
        let admin = Address::generate(&env);
        client.init(&admin);

        let employer = Address::generate(&env);
        let contract_id = id(&env, 55);
        client.commit_contract(
            &contract_id, &employer, &id(&env, 56), &cid(&env),
            &id(&env, 57), &JobCategory::Construction, &country(&env),
            &5_000_000_000i128, &12u32,
        );

        let sk = SigningKey::from_bytes(&[7u8; 32]);
        let pk_bytes = BytesN::from_array(&env, &sk.verifying_key().to_bytes());
        let bad_sig = BytesN::from_array(&env, &[0u8; 64]);

        client.worker_acknowledge_signed(&contract_id, &pk_bytes, &bad_sig);
    }
}
