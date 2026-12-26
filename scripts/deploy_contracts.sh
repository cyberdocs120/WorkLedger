#!/usr/bin/env bash
# =============================================================================
# deploy_contracts.sh — deploy all three WorkLedger Soroban contracts.
#
# Prerequisites:
#   - Rust + wasm32-unknown-unknown target
#   - stellar CLI >= 0.9
#   - DEPLOYER_SECRET env var (Stellar secret key)
#
# Usage:
#   DEPLOYER_SECRET=S... ./scripts/deploy_contracts.sh [testnet|mainnet]
# =============================================================================

set -euo pipefail

NETWORK="${1:-testnet}"
RPC_URL="https://soroban-testnet.stellar.org"
PASSPHRASE="Test SDF Network ; September 2015"

if [[ "$NETWORK" == "mainnet" ]]; then
  RPC_URL="https://soroban-mainnet.stellar.org"
  PASSPHRASE="Public Global Stellar Network ; September 2015"
fi

[[ -z "${DEPLOYER_SECRET:-}" ]] && { echo "ERROR: DEPLOYER_SECRET required"; exit 1; }

echo "=== WorkLedger Contract Deployment ($NETWORK) ==="

# Build
echo "Building contracts..."
cargo build --release --target wasm32-unknown-unknown 2>&1 | tail -3

WASM="target/wasm32-unknown-unknown/release"
ARGS="--source-account $DEPLOYER_SECRET --network $NETWORK --rpc-url $RPC_URL --network-passphrase '$PASSPHRASE'"

deploy() {
  local name=$1 wasm=$2
  echo -n "Deploying $name... "
  local id
  id=$(eval stellar contract deploy --wasm "$wasm" $ARGS 2>&1 | grep -E '^C[A-Z0-9]{55}$' | head -1)
  [[ -z "$id" ]] && { echo "FAILED"; exit 1; }
  echo "$id"
  echo "$id"
}

ADMIN=$(stellar account address --source "$DEPLOYER_SECRET")

REGISTRY_ID=$(deploy   "ContractRegistry" "$WASM/contract_registry.wasm")
PAYROLL_ID=$(deploy    "PayrollLedger"    "$WASM/payroll_ledger.wasm")
DISPUTE_ID=$(deploy    "DisputeRegistry"  "$WASM/dispute_registry.wasm")
ZK_VERIFIER_ID=$(deploy "ZkWageVerifier"  "$WASM/zk_wage_verifier.wasm")

echo ""
echo "Initialising..."

for contract_id in "$REGISTRY_ID" "$PAYROLL_ID" "$DISPUTE_ID"; do
  eval stellar contract invoke --id "$contract_id" $ARGS \
    -- init --admin "$ADMIN"
done

VK_HASH="${ZK_VERIFIER_KEY_HASH:-0000000000000000000000000000000000000000000000000000000000000001}"
eval stellar contract invoke --id "$ZK_VERIFIER_ID" $ARGS \
  -- init --admin "$ADMIN" --verifier_key_hash "$VK_HASH"

if [[ -n "${USDC_SAC_ID:-}" ]]; then
  echo "Configuring USDC SAC ($USDC_SAC_ID) on PayrollLedger..."
  eval stellar contract invoke --id "$PAYROLL_ID" $ARGS \
    -- set_usdc_token --usdc_token "$USDC_SAC_ID"
fi

cat > .env.contracts <<EOF
# Auto-generated — do not commit
CONTRACT_REGISTRY_ID=$REGISTRY_ID
PAYROLL_LEDGER_ID=$PAYROLL_ID
DISPUTE_REGISTRY_ID=$DISPUTE_ID
ZK_WAGE_VERIFIER_ID=$ZK_VERIFIER_ID
EOF

echo ""
echo "=== Done ==="
cat .env.contracts
