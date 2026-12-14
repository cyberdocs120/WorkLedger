# Security Policy

## Reporting a vulnerability

**Do not open a public GitHub issue for security vulnerabilities.**

Email: security@workledger.dev

We acknowledge receipt within 48 hours and aim to publish a fix within 14 days for critical issues.

## Scope

In scope:
- All Soroban smart contracts
- Go API and event streamer
- React Native mobile app
- Next.js web dashboard
- Python ML service
- Worker key derivation and PIN-based signing

Out of scope: third-party dependencies, the Stellar protocol itself.

## Worker data

Worker national ID hashes, contract PDFs, and dispute evidence are
sensitive. Any security issue that could expose worker identity is treated
as critical priority regardless of CVSS score.
