# WorkLedger

**On-chain migrant worker labour contract registry on Stellar Soroban.**

Employers commit tamper-proof labour contracts to the blockchain before workers travel. Workers verify their contract on a cheap Android phone by scanning a QR code — no crypto wallet required. Payroll is recorded on-chain. Disputes are raised with IPFS-anchored evidence. An ML service flags below-minimum wages and high-risk employers before contracts are submitted.

---

## The problem

Two-thirds of migrant workers are underpaid. Contract substitution — where workers sign one agreement in their home country and arrive to find completely different terms — appears in 61% of recorded abuse cases globally. Six in seven underpaid workers never attempt to recover their wages. The existing tools (paper contracts, embassy registrations, bilateral labour agreements) produce records that are mutable, siloed, and unverifiable.

WorkLedger makes the original contract immutable before the worker boards a plane, gives the worker a verifiable copy they can check at any point, and builds an on-chain payroll history that cannot be retroactively altered.

---

## How it works

```
Employer fills form → PDF uploaded to IPFS → CID + SHA-256 committed to Soroban
                                                           │
                                               ML fraud score calculated
                                               (wage anomaly, employer history)
                                                           │
                                               QR code printed on paper contract
                                                           │
Worker scans QR (no wallet) → GET /verify (public) → IPFS hash checked on-chain
                                                           │
                                               Worker enters 6-digit PIN
                                               PIN derives Ed25519 key in memory
                                               Signature sent → contract acknowledged
                                                           │
Every month: employer pays USDC → Go backend records payment on-chain
If payment date passes without payment → missed payment recorded automatically
                                                           │
Worker raises dispute → evidence uploaded to IPFS → CID committed to Soroban
Regulator reviews → resolution recorded on-chain
```

---

## Three Soroban contracts

| Contract | Responsibility |
|----------|---------------|
| `ContractRegistry` | Commits contract CID + hash + financial terms. Worker acknowledgement. Status lifecycle. |
| `PayrollLedger` | Records every payment (with Stellar TX hash) and every missed payment period. |
| `DisputeRegistry` | Raises disputes with IPFS evidence hashes. Full status lifecycle with per-employer index for ML scoring. |

---

## Stack

| Layer | Technology | Why |
|-------|-----------|-----|
| Smart contracts | Rust / Soroban | Sub-cent fees, 5s finality, USDC native |
| Worker mobile app | React Native + Expo | Android-first, offline QR viewing, PIN auth, APK sideload |
| Employer/regulator web | Next.js 15 + Server Actions | IPFS upload server-side, credentials never reach browser |
| API + event streamer | Go (chi) | Goroutines for ledger streaming, single binary, fast |
| Fraud/wage ML | Python / FastAPI | scikit-learn, ILO wage reference data, isolated microservice |
| Database | PostgreSQL | Off-chain mirror of on-chain state, payroll history |
| Session cache | Redis | JWT session, rate limiting |
| Contract PDF storage | IPFS via Pinata | Content-addressed, CID committed on-chain |

---

## Worker authentication

Workers — low-income migrants in construction, domestic work, healthcare — cannot manage seed phrases. WorkLedger uses PIN-derived Ed25519 signing:

1. During onboarding, the worker sets a 6-digit PIN.
2. The app derives a signing key: `ed25519.fromSeed(SHA-256(worker_id_hash + ":" + pin))`
3. The public key is registered with the backend. The private key is never stored.
4. For every signed operation (acknowledge, raise dispute), the worker enters their PIN.
5. The Go backend verifies the Ed25519 signature against the registered public key.
6. A short-lived JWT is issued for authenticated API calls.

This is implemented with `@noble/ed25519` (audited, pure JS, no native module).

---

## Privacy

No personal data is ever stored on-chain:

| Data | On-chain | Off-chain |
|------|----------|-----------|
| Contract commitment hash | ✅ | — |
| Employer Stellar address | ✅ | — |
| `SHA-256(worker_national_id)` — never the ID itself | ✅ | — |
| Salary, job category, duration | ✅ | — |
| Payroll TX hashes | ✅ | — |
| Dispute evidence hashes (IPFS CIDs) | ✅ | — |
| Worker name, passport, address | — | Encrypted, employer + worker keys only |
| Contract PDF | — | IPFS (CID on-chain) |

---

## ML fraud scoring

The Python ML service runs two checks on every new contract:

**Wage anomaly detection** — compares the proposed salary against ILO Global Wage Report 2025/26 reference data for the job category and destination country. Flags contracts below the reference minimum.

**Employer credibility scoring** — builds a 0–1 credibility score from the employer's on-chain history: dispute rate, missed payment rate, underpayment frequency, contract completion rate. New employers get a slight uncertainty penalty.

A high fraud score does not block a contract — it flags it for human review on the employer dashboard and notifies the regulator.

---

## Repository structure

```
WorkLedger/
├── contracts/                      # Soroban Rust contracts
│   ├── contract-registry/
│   ├── payroll-ledger/
│   └── dispute-registry/
├── api/                            # Go API (chi + pgx + stellar-go)
│   ├── cmd/server/main.go
│   └── internal/
│       ├── handlers/               # HTTP handlers
│       ├── stellar/                # Soroban client + ledger streamer
│       ├── ipfs/                   # Pinata client
│       ├── fraud/                  # ML service HTTP client
│       ├── db/                     # PostgreSQL repos + migrations
│       ├── models/                 # Domain types
│       └── middleware/             # JWT auth + RBAC
├── ml/                             # Python FastAPI ML service
│   ├── models/contract_scorer.py
│   ├── routers/score.py
│   ├── schemas/contract.py
│   └── tests/
├── mobile/                         # React Native + Expo worker app
│   └── src/
│       ├── screens/                # ScanScreen, DisputeScreen
│       ├── components/             # ContractCard, PINModal
│       ├── services/               # API client, Ed25519 PIN auth
│       └── i18n/                   # English + Arabic translations
├── web/                            # Next.js 15 dashboard
│   ├── app/dashboard/contracts/    # Contract creation + Server Actions
│   ├── app/disputes/               # Dispute management
│   └── lib/api.ts
├── docs/
├── scripts/
│   ├── deploy_contracts.sh
│   └── demo.sh
├── docker-compose.yml
└── .env.example
```

---

## Quick start

```bash
# 1. Clone
git clone https://github.com/cyberdocs120/WorkLedger.git
cd WorkLedger
cp .env.example .env  # fill in your keys

# 2. Infrastructure
docker compose up -d

# 3. Build + test Soroban contracts
cargo test
cargo build --release --target wasm32-unknown-unknown

# 4. Deploy contracts to testnet
export DEPLOYER_SECRET=SXXX...
./scripts/deploy_contracts.sh

# 5. Run Go API
cd api && go run ./cmd/server

# 6. Run ML service
cd ml && pip install -r requirements.txt && uvicorn ml.main:app --port 8000

# 7. Run web dashboard
cd web && npm install && npm run dev

# 8. Run mobile app
cd mobile && npm install && npx expo start
```

---

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Security issues: see [SECURITY.md](SECURITY.md).

## License

Apache 2.0 — see [LICENSE](LICENSE).
