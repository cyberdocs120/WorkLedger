//! # WorkerSmartAccount
//!
//! Soroban Custom Account (`__check_auth`) giving every migrant worker a real,
//! non-custodial Stellar `C...` smart account controlled by their PIN-derived
//! Ed25519 public key — without seed phrases or XLM gas management.
//!
//! Combined with Soroban delegated auth / fee sponsorship, a worker's phone
//! signs transactions in memory (`ed25519_verify`) and can hold USDC/EURC
//! directly and satisfy native `worker.require_auth()` in WorkLedger contracts.

#![no_std]

use soroban_sdk::{
    auth::{Context, CustomAccountInterface},
    contract, contracterror, contractimpl, contracttype,
    crypto::Hash,
    Bytes, BytesN, Env, Vec,
};

#[contracttype]
#[derive(Clone)]
pub enum DataKey {
    OwnerPubKey,
}

#[contracterror]
#[derive(Copy, Clone, Debug, Eq, PartialEq, PartialOrd, Ord)]
#[repr(u32)]
pub enum AccountError {
    NotInitialised = 1,
    InvalidSignature = 2,
}

#[contract]
pub struct WorkerSmartAccount;

#[contractimpl]
impl WorkerSmartAccount {
    /// Bind this smart account to the worker's PIN-derived Ed25519 public key.
    pub fn init(env: Env, owner_pubkey: BytesN<32>) {
        if env.storage().instance().has(&DataKey::OwnerPubKey) {
            panic!("already initialised");
        }
        env.storage()
            .instance()
            .set(&DataKey::OwnerPubKey, &owner_pubkey);
    }

    /// Rotate the worker's Ed25519 public key (e.g. PIN reset).
    /// Requires authorization from this smart account itself (`__check_auth`).
    pub fn rotate_key(env: Env, new_pubkey: BytesN<32>) {
        env.current_contract_address().require_auth();
        env.storage()
            .instance()
            .set(&DataKey::OwnerPubKey, &new_pubkey);
    }

    pub fn get_owner_pubkey(env: Env) -> BytesN<32> {
        env.storage()
            .instance()
            .get(&DataKey::OwnerPubKey)
            .expect("not initialised")
    }
}

#[contractimpl]
impl CustomAccountInterface for WorkerSmartAccount {
    type Signature = BytesN<64>;
    type Error = AccountError;

    #[allow(non_snake_case)]
    fn __check_auth(
        env: Env,
        signature_payload: Hash<32>,
        signature: BytesN<64>,
        _auth_contexts: Vec<Context>,
    ) -> Result<(), AccountError> {
        let pubkey: BytesN<32> = env
            .storage()
            .instance()
            .get(&DataKey::OwnerPubKey)
            .ok_or(AccountError::NotInitialised)?;

        let msg = Bytes::from_array(&env, &signature_payload.to_array());
        env.crypto().ed25519_verify(&pubkey, &msg, &signature);
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use ed25519_dalek::{Signer, SigningKey};
    use soroban_sdk::{testutils::Address as _, token, Address, Env};

    #[test]
    fn test_init_and_check_auth_valid_signature() {
        let env = Env::default();
        let acc_id = env.register(WorkerSmartAccount, ());
        let client = WorkerSmartAccountClient::new(&env, &acc_id);

        let sk = SigningKey::from_bytes(&[11u8; 32]);
        let pk = BytesN::from_array(&env, &sk.verifying_key().to_bytes());
        client.init(&pk);

        assert_eq!(client.get_owner_pubkey(), pk);

        let hash = env.crypto().sha256(&Bytes::from_array(&env, b"test-payload"));
        let sig = BytesN::from_array(&env, &sk.sign(&hash.to_array()).to_bytes());
        let res = env.as_contract(&acc_id, || {
            WorkerSmartAccount::__check_auth(
                env.clone(),
                hash,
                sig,
                Vec::new(&env),
            )
        });
        assert!(res.is_ok());
    }

    #[test]
    #[should_panic]
    fn test_check_auth_rejects_invalid_signature() {
        let env = Env::default();
        let acc_id = env.register(WorkerSmartAccount, ());
        let client = WorkerSmartAccountClient::new(&env, &acc_id);

        let sk = SigningKey::from_bytes(&[12u8; 32]);
        let pk = BytesN::from_array(&env, &sk.verifying_key().to_bytes());
        client.init(&pk);

        let hash = env.crypto().sha256(&Bytes::from_array(&env, b"bad-payload"));
        let bad_sig = BytesN::from_array(&env, &[0u8; 64]);
        env.as_contract(&acc_id, || {
            let _ = WorkerSmartAccount::__check_auth(
                env.clone(),
                hash,
                bad_sig,
                Vec::new(&env),
            );
        });
    }

    #[test]
    fn test_smart_account_can_hold_usdc() {
        let env = Env::default();
        env.mock_all_auths();

        let acc_id = env.register(WorkerSmartAccount, ());
        let acc_client = WorkerSmartAccountClient::new(&env, &acc_id);
        let sk = SigningKey::from_bytes(&[13u8; 32]);
        acc_client.init(&BytesN::from_array(&env, &sk.verifying_key().to_bytes()));

        let token_admin = Address::generate(&env);
        let sac = env.register_stellar_asset_contract_v2(token_admin);
        let usdc_admin = token::StellarAssetClient::new(&env, &sac.address());
        let usdc = token::Client::new(&env, &sac.address());

        usdc_admin.mint(&acc_id, &5_000_000_000i128);
        assert_eq!(usdc.balance(&acc_id), 5_000_000_000i128);
    }
}
