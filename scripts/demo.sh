#!/usr/bin/env bash
# =============================================================================
# demo.sh — end-to-end demo: register contract → worker verifies → dispute.
#
# Requires: running API (localhost:8080), running ML service (localhost:8000),
#           deployed contracts (.env.contracts), curl + jq.
# =============================================================================

set -euo pipefail
source .env.contracts 2>/dev/null || { echo "Run deploy_contracts.sh first"; exit 1; }

API="${API_URL:-http://localhost:8080}"
echo "=== WorkLedger End-to-End Demo ==="
echo "API: $API"
echo ""

# 1. Register contract
echo "1. Registering labour contract..."
RESP=$(curl -s -X POST "$API/api/v1/contracts" \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $EMPLOYER_TOKEN" \
  -d '{
    "employerAddress": "GDEMO00000000000000000000000000000000000000000000000000000",
    "workerIdHash":    "a665a45920422f9d417e4867efdc4fb8a04a1f3fff1fa07e998e86f7f7a27ae3",
    "termsCid":        "bafybeigdyrzt5sfp7udm7hu76uh7y26nf3efuylqabf3oclgtqy55fbzdi",
    "termsHash":       "a665a45920422f9d417e4867efdc4fb8a04a1f3fff1fa07e998e86f7f7a27ae3",
    "jobCategory":     "Construction",
    "destinationCountry": "SA",
    "monthlySalaryUsdc": 500,
    "durationMonths":  12
  }')

CONTRACT_ID=$(echo "$RESP" | jq -r '.contractId')
TX_HASH=$(echo "$RESP" | jq -r '.stellarTxHash')
FRAUD_SCORE=$(echo "$RESP" | jq -r '.fraudScore.score // "N/A"')

echo "   Contract ID:   $CONTRACT_ID"
echo "   Stellar TX:    $TX_HASH"
echo "   Fraud score:   $FRAUD_SCORE"
echo ""

# 2. Worker verifies (no auth required)
echo "2. Worker scans QR and verifies contract..."
VERIFY=$(curl -s "$API/api/v1/contracts/$CONTRACT_ID/verify")
echo "$VERIFY" | jq '{contractId, status, isIntact, jobCategory, monthlySalaryUsdc}'
echo ""

# 3. Worker acknowledges
echo "3. Worker acknowledges (PIN flow)..."
ACK=$(curl -s -X POST "$API/api/v1/contracts/$CONTRACT_ID/acknowledge" \
  -H "Authorization: Bearer $WORKER_TOKEN")
echo "$ACK" | jq '{status, stellarTxHash}'
echo ""

# 4. Raise a dispute
echo "4. Worker raises wage theft dispute..."
DISPUTE=$(curl -s -X POST "$API/api/v1/disputes" \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $WORKER_TOKEN" \
  -d "{
    \"contractId\":       \"$CONTRACT_ID\",
    \"workerIdHash\":     \"a665a45920422f9d417e4867efdc4fb8a04a1f3fff1fa07e998e86f7f7a27ae3\",
    \"claimType\":        \"WageTheft\",
    \"amountClaimedUsdc\": 500,
    \"evidenceCid\":      \"bafybeievidence0000000000000000000000000000000000000000000\",
    \"evidenceHash\":     \"b665a45920422f9d417e4867efdc4fb8a04a1f3fff1fa07e998e86f7f7a27ae3\",
    \"workerPinSignature\": \"stub_sig\"
  }")

DISPUTE_ID=$(echo "$DISPUTE" | jq -r '.disputeId')
echo "   Dispute ID: $DISPUTE_ID"
echo ""

echo "=== Demo complete ==="
echo "View contracts at: http://localhost:3000/dashboard/contracts"
