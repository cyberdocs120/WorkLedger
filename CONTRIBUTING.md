# Contributing to WorkLedger

## Getting started

1. Fork the repository and create a branch from `main`.
2. Read [docs/guides/development-setup.md](docs/guides/development-setup.md).
3. Make focused commits following the conventions below.
4. Open a pull request against `main`.

## Commit conventions

We follow [Conventional Commits](https://www.conventionalcommits.org/):

```
<type>(scope): <short summary>
```

Types: `feat`, `fix`, `docs`, `test`, `refactor`, `chore`, `ci`

Scopes: `contracts`, `api`, `mobile`, `web`, `ml`, `docs`, `scripts`, `ci`

## Code style

- **Rust**: `cargo fmt` + `cargo clippy` — zero warnings.
- **Go**: `gofmt` + `golangci-lint` before committing.
- **TypeScript**: `eslint` + `prettier` — configs at repo root.
- **Python**: `ruff` + `black`.

## Testing

- Soroban contracts: unit tests in `#[cfg(test)]` per contract.
- Go: table-driven tests alongside each package.
- React Native: Jest + React Native Testing Library.
- Next.js: Vitest for server actions and utilities.
- Python ML: pytest for model scoring logic.

## Security

Do not open public issues for security vulnerabilities. See [SECURITY.md](SECURITY.md).

## Privacy

This project handles sensitive worker data. Any contribution that touches
personally identifiable information (PII) must keep all PII off-chain and
encrypted at rest. See [docs/guides/privacy.md](docs/guides/privacy.md).
