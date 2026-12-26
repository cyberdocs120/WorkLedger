//! # PayrollLedger
//!
//! Records every wage payment and missed payment for active labour contracts.
//!
//! ## Wage theft detection
//!
//! The Go backend monitors active contracts and calls `record_missed_payment`
//! when an expected payroll date passes without a matching `record_payment`.
//! Missed payment records are what the DisputeRegistry and the ML fraud scorer
//! use to calculate an employer's credibility score.
//!
//! ## Payment recording
//!
//! Payments are recorded by the backend after a Stellar USDC transaction
//! is confirmed on-chain. The `stellar_tx_hash` links every payroll record
//! to the actual Stellar payment transaction — anyone can independently
//! verify the payment on Stellar Explorer.
//!
//! ## Underpayment
//!
//! If the employer pays less than the contracted amount, the backend records
//! both `amount_paid_stroops` and the contracted amount. The delta is flagged
//! as an underpayment and surfaced in the worker's app.

#![no_std]

use soroban_sdk::{
    contract, contractimpl, contracttype, symbol_short, token,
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
    UsdcToken,
    AllowlistedToken(Address),
    ContractToken(BytesN<32>),
    EscrowBalance(BytesN<32>),
    Payment(BytesN<32>),
    ContractPayments(BytesN<32>),
    MissedPayment(BytesN<32>),
    ContractMissed(BytesN<32>),
}

// ── Types ─────────────────────────────────────────────────────────────────────

#[contracttype]
#[derive(Clone, Debug)]
pub struct PaymentRecord {
    pub payment_id: BytesN<32>,
    pub contract_id: BytesN<32>,
    /// Payment period in YYYYMM format (e.g. 202603 = March 2026).
    pub period: u32,
    /// Amount actually paid in USDC stroops.
    pub amount_paid_stroops: i128,
    /// Amount contracted in USDC stroops (from ContractRegistry).
    pub amount_contracted_stroops: i128,
    /// Stellar transaction hash of the actual USDC payment.
    pub stellar_tx_hash: Bytes,
    /// Ledger timestamp when this record was written.
    pub recorded_at: u64,
    /// True if amount_paid < amount_contracted.
    pub is_underpayment: bool,
}

#[contracttype]
#[derive(Clone, Debug)]
pub struct MissedPaymentRecord {
    pub missed_id: BytesN<32>,
    pub contract_id: BytesN<32>,
    /// Payment period that was missed.
    pub period: u32,
    /// Amount that was due.
    pub amount_due_stroops: i128,
    pub recorded_at: u64,
    /// True once the payment is eventually made (late payment).
    pub subsequently_paid: bool,
}

// ── Events ────────────────────────────────────────────────────────────────────

const EVT_PAID: Symbol = symbol_short!("PAID");
const EVT_MISSED: Symbol = symbol_short!("MISSED");
const EVT_ESCROW_DEP: Symbol = symbol_short!("ESC_DEP");
const EVT_ESCROW_REL: Symbol = symbol_short!("ESC_REL");

// ── Contract ──────────────────────────────────────────────────────────────────

#[contract]
pub struct PayrollLedger;

#[contractimpl]
impl PayrollLedger {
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

    /// Configure the default Stellar Asset Contract (SAC) address (e.g. USDC)
    /// and allowlist it automatically.
    pub fn set_usdc_token(env: Env, usdc_token: Address) {
        Self::require_admin(&env);
        env.storage().persistent().set(&DataKey::UsdcToken, &usdc_token);
        env.storage()
            .persistent()
            .set(&DataKey::AllowlistedToken(usdc_token), &symbol_short!("USDC"));
    }

    /// Allowlist a stablecoin SAC (e.g. USDC, EURC, PYUSD, USDT0) for payroll.
    pub fn allowlist_token(env: Env, token_addr: Address, currency_symbol: Symbol) {
        Self::require_admin(&env);
        env.storage()
            .persistent()
            .set(&DataKey::AllowlistedToken(token_addr), &currency_symbol);
    }

    /// Assign an allowlisted stablecoin SAC to a specific labour contract.
    pub fn set_contract_token(env: Env, contract_id: BytesN<32>, token_addr: Address) {
        Self::require_admin(&env);
        if !env
            .storage()
            .persistent()
            .has(&DataKey::AllowlistedToken(token_addr.clone()))
        {
            panic!("token is not allowlisted");
        }
        env.storage()
            .persistent()
            .set(&DataKey::ContractToken(contract_id), &token_addr);
    }

    pub fn get_contract_token(env: Env, contract_id: BytesN<32>) -> Address {
        Self::resolve_token(&env, &contract_id)
    }

    /// Pay wages directly on-chain in USDC via the Stellar Asset Contract (SAC).
    /// Transfers `amount_paid_stroops` from `employer` to `worker_payout` and
    /// atomically records the payment (flagging underpayment if below contracted).
    pub fn pay_wage(
        env: Env,
        payment_id: BytesN<32>,
        contract_id: BytesN<32>,
        employer: Address,
        worker_payout: Address,
        period: u32,
        amount_paid_stroops: i128,
        amount_contracted_stroops: i128,
    ) -> PaymentRecord {
        Self::require_not_paused(&env);
        employer.require_auth();

        if env.storage().persistent().has(&DataKey::Payment(payment_id.clone())) {
            panic!("payment_id already exists");
        }
        if amount_paid_stroops <= 0 {
            panic!("payment amount must be positive");
        }

        let token_addr = Self::resolve_token(&env, &contract_id);
        let token_client = token::Client::new(&env, &token_addr);
        token_client.transfer(&employer, &worker_payout, &amount_paid_stroops);

        Self::save_payment_record(
            &env,
            payment_id,
            contract_id,
            period,
            amount_paid_stroops,
            amount_contracted_stroops,
            Bytes::from_slice(&env, b"soroban-sac-transfer"),
        )
    }

    /// Employer deposits USDC into on-chain wage escrow for a contract.
    pub fn escrow_deposit(
        env: Env,
        contract_id: BytesN<32>,
        employer: Address,
        amount_stroops: i128,
    ) -> i128 {
        Self::require_not_paused(&env);
        employer.require_auth();
        if amount_stroops <= 0 {
            panic!("deposit amount must be positive");
        }

        let token_addr = Self::resolve_token(&env, &contract_id);
        let token_client = token::Client::new(&env, &token_addr);
        token_client.transfer(&employer, &env.current_contract_address(), &amount_stroops);

        let current: i128 = env
            .storage()
            .persistent()
            .get(&DataKey::EscrowBalance(contract_id.clone()))
            .unwrap_or(0);
        let updated = current + amount_stroops;
        env.storage()
            .persistent()
            .set(&DataKey::EscrowBalance(contract_id.clone()), &updated);

        env.events().publish((EVT_ESCROW_DEP, contract_id), updated);
        updated
    }

    /// Release escrowed USDC wages to the worker's payout address and record payment.
    pub fn release_escrow(
        env: Env,
        payment_id: BytesN<32>,
        contract_id: BytesN<32>,
        worker_payout: Address,
        period: u32,
        amount_stroops: i128,
        amount_contracted_stroops: i128,
    ) -> PaymentRecord {
        Self::require_not_paused(&env);
        Self::require_admin(&env);

        if env.storage().persistent().has(&DataKey::Payment(payment_id.clone())) {
            panic!("payment_id already exists");
        }
        if amount_stroops <= 0 {
            panic!("release amount must be positive");
        }

        let balance: i128 = env
            .storage()
            .persistent()
            .get(&DataKey::EscrowBalance(contract_id.clone()))
            .unwrap_or(0);
        if balance < amount_stroops {
            panic!("insufficient escrow balance");
        }

        let token_addr = Self::resolve_token(&env, &contract_id);
        let token_client = token::Client::new(&env, &token_addr);
        token_client.transfer(&env.current_contract_address(), &worker_payout, &amount_stroops);

        let remaining = balance - amount_stroops;
        env.storage()
            .persistent()
            .set(&DataKey::EscrowBalance(contract_id.clone()), &remaining);
        env.events().publish((EVT_ESCROW_REL, contract_id.clone()), amount_stroops);

        Self::save_payment_record(
            &env,
            payment_id,
            contract_id,
            period,
            amount_stroops,
            amount_contracted_stroops,
            Bytes::from_slice(&env, b"soroban-escrow-release"),
        )
    }

    pub fn get_escrow_balance(env: Env, contract_id: BytesN<32>) -> i128 {
        env.storage()
            .persistent()
            .get(&DataKey::EscrowBalance(contract_id))
            .unwrap_or(0)
    }

    /// Record a wage payment. Only admin (backend) may call this.
    pub fn record_payment(
        env: Env,
        payment_id: BytesN<32>,
        contract_id: BytesN<32>,
        period: u32,
        amount_paid_stroops: i128,
        amount_contracted_stroops: i128,
        stellar_tx_hash: Bytes,
    ) -> PaymentRecord {
        Self::require_not_paused(&env);
        Self::require_admin(&env);

        if env
            .storage()
            .persistent()
            .has(&DataKey::Payment(payment_id.clone()))
        {
            panic!("payment_id already exists");
        }

        if amount_paid_stroops <= 0 {
            panic!("payment amount must be positive");
        }

        let record = PaymentRecord {
            payment_id: payment_id.clone(),
            contract_id: contract_id.clone(),
            period,
            amount_paid_stroops,
            amount_contracted_stroops,
            stellar_tx_hash,
            recorded_at: env.ledger().timestamp(),
            is_underpayment: amount_paid_stroops < amount_contracted_stroops,
        };

        env.storage()
            .persistent()
            .set(&DataKey::Payment(payment_id.clone()), &record);

        let mut list: Vec<BytesN<32>> = env
            .storage()
            .persistent()
            .get(&DataKey::ContractPayments(contract_id.clone()))
            .unwrap_or(Vec::new(&env));
        list.push_back(payment_id.clone());
        env.storage()
            .persistent()
            .set(&DataKey::ContractPayments(contract_id), &list);

        env.events().publish((EVT_PAID, payment_id), record.clone());
        record
    }

    /// Record a missed payment period. Called by the Go backend when a
    /// payroll date passes without a matching payment on-chain.
    pub fn record_missed_payment(
        env: Env,
        missed_id: BytesN<32>,
        contract_id: BytesN<32>,
        period: u32,
        amount_due_stroops: i128,
    ) -> MissedPaymentRecord {
        Self::require_admin(&env);

        if env
            .storage()
            .persistent()
            .has(&DataKey::MissedPayment(missed_id.clone()))
        {
            panic!("missed_id already exists");
        }

        let record = MissedPaymentRecord {
            missed_id: missed_id.clone(),
            contract_id: contract_id.clone(),
            period,
            amount_due_stroops,
            recorded_at: env.ledger().timestamp(),
            subsequently_paid: false,
        };

        env.storage()
            .persistent()
            .set(&DataKey::MissedPayment(missed_id.clone()), &record);

        let mut list: Vec<BytesN<32>> = env
            .storage()
            .persistent()
            .get(&DataKey::ContractMissed(contract_id.clone()))
            .unwrap_or(Vec::new(&env));
        list.push_back(missed_id.clone());
        env.storage()
            .persistent()
            .set(&DataKey::ContractMissed(contract_id), &list);

        env.events()
            .publish((EVT_MISSED, missed_id), record.clone());
        record
    }

    /// Mark a previously missed payment as subsequently paid (late payment).
    pub fn mark_subsequently_paid(env: Env, missed_id: BytesN<32>) {
        Self::require_admin(&env);
        let mut record: MissedPaymentRecord = env
            .storage()
            .persistent()
            .get(&DataKey::MissedPayment(missed_id.clone()))
            .expect("missed payment not found");
        record.subsequently_paid = true;
        env.storage()
            .persistent()
            .set(&DataKey::MissedPayment(missed_id), &record);
    }

    // ── Queries ───────────────────────────────────────────────────────────────

    pub fn get_payment(env: Env, payment_id: BytesN<32>) -> PaymentRecord {
        env.storage()
            .persistent()
            .get(&DataKey::Payment(payment_id))
            .expect("payment not found")
    }

    pub fn get_contract_payments(env: Env, contract_id: BytesN<32>) -> Vec<BytesN<32>> {
        env.storage()
            .persistent()
            .get(&DataKey::ContractPayments(contract_id))
            .unwrap_or(Vec::new(&env))
    }

    pub fn get_missed_payment(env: Env, missed_id: BytesN<32>) -> MissedPaymentRecord {
        env.storage()
            .persistent()
            .get(&DataKey::MissedPayment(missed_id))
            .expect("missed payment not found")
    }

    pub fn get_contract_missed_payments(env: Env, contract_id: BytesN<32>) -> Vec<BytesN<32>> {
        env.storage()
            .persistent()
            .get(&DataKey::ContractMissed(contract_id))
            .unwrap_or(Vec::new(&env))
    }

    // ── Internal ──────────────────────────────────────────────────────────────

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

    fn resolve_token(env: &Env, contract_id: &BytesN<32>) -> Address {
        if let Some(tok) = env
            .storage()
            .persistent()
            .get(&DataKey::ContractToken(contract_id.clone()))
        {
            return tok;
        }
        Self::require_usdc_token(env)
    }

    fn require_usdc_token(env: &Env) -> Address {
        env.storage()
            .persistent()
            .get(&DataKey::UsdcToken)
            .expect("usdc_token not configured")
    }

    fn save_payment_record(
        env: &Env,
        payment_id: BytesN<32>,
        contract_id: BytesN<32>,
        period: u32,
        amount_paid_stroops: i128,
        amount_contracted_stroops: i128,
        stellar_tx_hash: Bytes,
    ) -> PaymentRecord {
        let record = PaymentRecord {
            payment_id: payment_id.clone(),
            contract_id: contract_id.clone(),
            period,
            amount_paid_stroops,
            amount_contracted_stroops,
            stellar_tx_hash,
            recorded_at: env.ledger().timestamp(),
            is_underpayment: amount_paid_stroops < amount_contracted_stroops,
        };

        env.storage()
            .persistent()
            .set(&DataKey::Payment(payment_id.clone()), &record);

        let mut list: Vec<BytesN<32>> = env
            .storage()
            .persistent()
            .get(&DataKey::ContractPayments(contract_id.clone()))
            .unwrap_or(Vec::new(env));
        list.push_back(payment_id.clone());
        env.storage()
            .persistent()
            .set(&DataKey::ContractPayments(contract_id), &list);

        env.events().publish((EVT_PAID, payment_id), record.clone());
        record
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

    fn tx(env: &Env) -> Bytes {
        Bytes::from_slice(env, b"abc123txhash")
    }

    #[test]
    fn test_record_payment() {
        let env = Env::default();
        env.mock_all_auths();

        let cid = env.register_contract(None, PayrollLedger);
        let client = PayrollLedgerClient::new(&env, &cid);
        let admin = Address::generate(&env);
        client.init(&admin);

        let record = client.record_payment(
            &id(&env, 1),
            &id(&env, 2),
            &202603u32,
            &5_000_000_000i128,
            &5_000_000_000i128,
            &tx(&env),
        );

        assert!(!record.is_underpayment);
        assert_eq!(record.period, 202603);
    }

    #[test]
    fn test_underpayment_flagged() {
        let env = Env::default();
        env.mock_all_auths();

        let cid = env.register_contract(None, PayrollLedger);
        let client = PayrollLedgerClient::new(&env, &cid);
        let admin = Address::generate(&env);
        client.init(&admin);

        let record = client.record_payment(
            &id(&env, 10),
            &id(&env, 11),
            &202604u32,
            &3_000_000_000i128, // paid 300 USDC
            &5_000_000_000i128, // owed 500 USDC
            &tx(&env),
        );

        assert!(record.is_underpayment);
    }

    #[test]
    fn test_missed_payment_and_subsequent_pay() {
        let env = Env::default();
        env.mock_all_auths();

        let cid = env.register_contract(None, PayrollLedger);
        let client = PayrollLedgerClient::new(&env, &cid);
        let admin = Address::generate(&env);
        client.init(&admin);

        client.record_missed_payment(
            &id(&env, 20),
            &id(&env, 21),
            &202605u32,
            &5_000_000_000i128,
        );

        let missed = client.get_missed_payment(&id(&env, 20));
        assert!(!missed.subsequently_paid);

        client.mark_subsequently_paid(&id(&env, 20));
        let updated = client.get_missed_payment(&id(&env, 20));
        assert!(updated.subsequently_paid);
    }

    #[test]
    fn test_pay_wage_sac_usdc_transfer() {
        let env = Env::default();
        env.mock_all_auths();

        let token_admin = Address::generate(&env);
        let sac = env.register_stellar_asset_contract_v2(token_admin);
        let usdc_addr = sac.address();
        let usdc_admin = token::StellarAssetClient::new(&env, &usdc_addr);
        let usdc = token::Client::new(&env, &usdc_addr);

        let employer = Address::generate(&env);
        let worker = Address::generate(&env);
        usdc_admin.mint(&employer, &10_000_000_000i128);

        let cid = env.register_contract(None, PayrollLedger);
        let client = PayrollLedgerClient::new(&env, &cid);
        let admin = Address::generate(&env);
        client.init(&admin);
        client.set_usdc_token(&usdc_addr);

        let record = client.pay_wage(
            &id(&env, 30),
            &id(&env, 31),
            &employer,
            &worker,
            &202606u32,
            &4_500_000_000i128,
            &5_000_000_000i128,
        );

        assert!(record.is_underpayment);
        assert_eq!(usdc.balance(&worker), 4_500_000_000i128);
        assert_eq!(usdc.balance(&employer), 5_500_000_000i128);
    }

    #[test]
    fn test_escrow_deposit_and_release() {
        let env = Env::default();
        env.mock_all_auths();

        let token_admin = Address::generate(&env);
        let sac = env.register_stellar_asset_contract_v2(token_admin);
        let usdc_addr = sac.address();
        let usdc_admin = token::StellarAssetClient::new(&env, &usdc_addr);
        let usdc = token::Client::new(&env, &usdc_addr);

        let employer = Address::generate(&env);
        let worker = Address::generate(&env);
        usdc_admin.mint(&employer, &10_000_000_000i128);

        let cid = env.register_contract(None, PayrollLedger);
        let client = PayrollLedgerClient::new(&env, &cid);
        let admin = Address::generate(&env);
        client.init(&admin);
        client.set_usdc_token(&usdc_addr);

        let contract_id = id(&env, 40);
        let escrowed = client.escrow_deposit(&contract_id, &employer, &6_000_000_000i128);
        assert_eq!(escrowed, 6_000_000_000i128);
        assert_eq!(client.get_escrow_balance(&contract_id), 6_000_000_000i128);

        let released = client.release_escrow(
            &id(&env, 41),
            &contract_id,
            &worker,
            &202607u32,
            &5_000_000_000i128,
            &5_000_000_000i128,
        );
        assert!(!released.is_underpayment);
        assert_eq!(usdc.balance(&worker), 5_000_000_000i128);
        assert_eq!(client.get_escrow_balance(&contract_id), 1_000_000_000i128);
    }
}
