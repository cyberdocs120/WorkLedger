# Architecture Overview

## System diagram

```
┌─────────────────────────────────────────────────────────────────────┐
│                           USERS                                     │
│                                                                     │
│  Worker (Android)         Employer (Browser)    Regulator (Browser) │
│  React Native + Expo      Next.js 15 dashboard  Next.js 15 view     │
│  PIN-derived Ed25519 key  Varial / MetaMask     REGULATOR_ROLE JWT  │
└──────────┬────────────────────────┬────────────────────┬────────────┘
           │                        │                    │
           │ WorkerSmartAccount     │ Signs XDR in-app   │ JWT + role
           ▼                        ▼                    ▼
┌─────────────────────────────────────────────────────────────────────┐
│                     Go API (chi router)                             │
│                                                                     │
│  ContractHandler  DisputeHandler  PayrollHandler  AuthHandler      │
│       │                │               │                           │
│  StellarClient    IPFSClient      PayrollMonitor  LedgerStreamer   │
│  (Soroban RPC)   (Pinata HTTP)   (6h cron)       (5s poll)        │
│       │                │                                           │
│  ┌────▼────────────────▼────────────────────────────────────────┐  │
│  │              PostgreSQL + Redis                              │  │
│  └──────────────────────────────────────────────────────────────┘  │
│                        │                                           │
│                 FraudScorer (HTTP)                                 │
└──────────────────────────┬──────────────────────────────────────────┘
                           │
              ┌────────────┴──────────────┐
              │                           │
    Soroban RPC / Horizon             Python ML (FastAPI)
              │                           │
┌─────────────▼───────────────────────┐  │  score/contract
│      Stellar Blockchain             │  │  score/employer
│                                     │  │  score/wage-anomaly
│  ContractRegistry                   │  │
│  PayrollLedger (SAC multi-ccy)      │
│  DisputeRegistry (RBAC)             │
│  WorkerSmartAccount (__check_auth)  │
│  ZkWageVerifier                     │
└─────────────────────────────────────┘
              │
            IPFS (Pinata)
         (contract PDFs — CIDs committed on-chain)
```

## Data flow: contract commitment

```
Employer fills form → Server Action uploads PDF to IPFS → CID + hash returned
         │
Wage anomaly check → ML service returns reference range + flags
         │
Server Action calls Go API POST /api/v1/contracts
         │
Go API calls ML service for fraud score (non-blocking)
         │
Go API calls StellarClient.CommitContract() → Soroban ContractRegistry
         │
Contract ID returned → QR code generated → printed on worker's paper contract
         │
Worker travels → scans QR → GET /api/v1/contracts/:id/verify (no auth)
         │
App fetches IPFS document → computes SHA-256 → compares to on-chain terms_hash
         │
Worker enters PIN → signWithPIN(payload, workerIdHash, pin) → signature
         │
POST /api/v1/contracts/:id/acknowledge → Soroban worker_acknowledge_signed() (ed25519_verify)
```

## Worker authentication (no wallet)

Workers are low-income migrants. Requiring them to manage a Stellar seed
phrase is not viable. Instead:

1. During onboarding, the worker sets a 6-digit PIN.
2. The app derives an Ed25519 signing key: `ed25519.fromSeed(SHA-256(worker_id_hash + ":" + pin))`
3. The derived public key is registered with the Go backend.
4. The private key is **never stored** — re-derived on demand.
5. For every signed operation (acknowledge, dispute), the worker enters their PIN.
6. Both the Go backend and the Soroban contracts (`ed25519_verify` / `WorkerSmartAccount.__check_auth`) verify the signature against the worker's public key.
7. A short-lived JWT is issued for authenticated API calls.

This gives cryptographic proof of worker authorisation without seed phrases,
hardware wallets, or any crypto-specific UX.

## Privacy model

| Data | On-chain (Soroban) | Off-chain |
|------|--------------------|-----------|
| Contract commitment hash | ✅ | — |
| Employer Stellar address | ✅ | — |
| Worker ID hash (SHA-256 of national ID) | ✅ | — |
| Salary, duration, job category | ✅ | — |
| Payroll records + missed payments | ✅ | — |
| Dispute records + evidence hashes | ✅ | — |
| Contract PDF | — | IPFS (CID on-chain) |
| Worker name, passport number, address | — | Encrypted, employer + worker keys |
| Raw dispute evidence files | — | IPFS (CID on-chain) |

**No personal data is ever stored on-chain.**
