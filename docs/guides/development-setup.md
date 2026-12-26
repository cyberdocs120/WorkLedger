# Development Setup

## Prerequisites

| Tool | Version | Install |
|------|---------|---------|
| Rust | ≥ 1.81 | `curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs \| sh` |
| wasm32 target | — | `rustup target add wasm32-unknown-unknown` |
| stellar CLI | ≥ 0.9 | `cargo install --locked stellar-cli --features opt` |
| Go | ≥ 1.25 | https://go.dev/dl |
| Python | 3.12 | `pyenv install 3.12` |
| Node.js | ≥ 22 | `nvm install 22` |
| Docker + Compose | — | Local PostgreSQL + Redis |
| Expo CLI | latest | `npm install -g expo-cli` |
| Varial (Freighter) / MetaMask | latest | Browser wallet extension |

---

## 1. Clone and configure

```bash
git clone https://github.com/cyberdocs120/WorkLedger.git
cd WorkLedger
cp .env.example .env
# Edit .env with your settings
```

---

## 2. Start infrastructure

```bash
docker compose up -d
# PostgreSQL on :5432, Redis on :6379
```

---

## 3. Build and test Soroban contracts

```bash
cargo test
cargo build --release --target wasm32-unknown-unknown
```

---

## 4. Deploy contracts to testnet

```bash
export DEPLOYER_SECRET=SXXX...
./scripts/deploy_contracts.sh testnet
# Addresses written to .env.contracts
```

---

## 5. Run the Go API

```bash
cd api
go mod download
go run ./cmd/server
# API: http://localhost:8080
# Swagger: http://localhost:8080/swagger
```

---

## 6. Run the Python ML service

```bash
cd ml
python -m venv .venv && source .venv/bin/activate
pip install -r requirements.txt
uvicorn ml.main:app --port 8000 --reload
```

---

## 7. Run the web dashboard

```bash
cd web
npm install
npm run dev
# Dashboard: http://localhost:3000
```

---

## 8. Run the mobile app

```bash
cd mobile
npm install
npx expo start
# Press 'a' for Android emulator, scan QR for physical device
```

---

## 9. Run the full demo

```bash
./scripts/demo.sh
```

---

## Environment variables

| Variable | Required | Description |
|----------|----------|-------------|
| `DEPLOYER_SECRET` | Scripts | Stellar deployer key |
| `JWT_SECRET` | Go API | HS256 signing secret |
| `DATABASE_URL` | Go API | PostgreSQL DSN |
| `REDIS_URL` | Go API | Redis connection string |
| `ML_SERVICE_URL` | Go API | Python ML service base URL |
| `SOROBAN_RPC_URL` | Go API | Soroban JSON-RPC endpoint |
| `CONTRACT_REGISTRY_ID` | Go API | Deployed `ContractRegistry` address (`C...`) |
| `PAYROLL_LEDGER_ID` | Go API | Deployed `PayrollLedger` address (`C...`) |
| `DISPUTE_REGISTRY_ID` | Go API | Deployed `DisputeRegistry` address (`C...`) |
| `USDC_SAC_ID` | Scripts | Optional Stellar Asset Contract ID for USDC |
| `ZK_VERIFIER_KEY_HASH` | Scripts | Optional 32-byte hex verifier key hash for `ZkWageVerifier` |
| `STELLAR_NETWORK_PASSPHRASE` | Go API | Network passphrase |
| `STELLAR_ADMIN_SECRET` | Go API | Admin key for Soroban calls |
| `PINATA_API_KEY` | Go API | Pinata IPFS API key |
| `PINATA_SECRET_KEY` | Go API | Pinata IPFS secret |
| `CONTRACT_REGISTRY_ID` | Go API | Deployed contract address |
| `PAYROLL_LEDGER_ID` | Go API | Deployed contract address |
| `DISPUTE_REGISTRY_ID` | Go API | Deployed contract address |

---

## Project structure

```
WorkLedger/
├── contracts/                      # Soroban Rust contracts
│   ├── contract-registry/          #   Labour contract commitment
│   ├── payroll-ledger/             #   Payment + missed payment records
│   └── dispute-registry/           #   Dispute lifecycle
├── api/                            # Go API
│   ├── cmd/server/main.go          #   Entry point, router, graceful shutdown
│   └── internal/
│       ├── handlers/               #   Contract + dispute HTTP handlers
│       ├── stellar/                #   Soroban client + ledger streamer
│       ├── ipfs/                   #   Pinata client
│       ├── fraud/                  #   ML service HTTP client
│       ├── db/                     #   Repository interfaces
│       ├── models/                 #   Domain types
│       └── middleware/             #   JWT auth + role checks
├── ml/                             # Python FastAPI ML service
│   ├── models/contract_scorer.py   #   Fraud + wage anomaly scoring
│   ├── routers/score.py            #   FastAPI endpoints
│   ├── schemas/contract.py         #   Pydantic models
│   └── tests/                      #   pytest suite
├── mobile/                         # React Native + Expo worker app
│   └── src/
│       ├── screens/                #   ScanScreen, DisputeScreen
│       ├── components/             #   ContractCard, PINModal
│       ├── services/               #   API client, PIN auth
│       └── i18n/                   #   en, ar translations
├── web/                            # Next.js 15 employer/regulator dashboard
│   ├── app/
│   │   ├── dashboard/contracts/    #   Contract creation form + actions
│   │   ├── disputes/               #   Dispute management
│   │   └── components/             #   FraudScore, WageRef, QR, Badge
│   └── lib/api.ts                  #   Typed API client
├── docs/
│   ├── architecture/overview.md
│   └── guides/development-setup.md
└── scripts/
    ├── deploy_contracts.sh
    └── demo.sh
```
