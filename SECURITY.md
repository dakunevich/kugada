# Security Policy

## Supported Versions

| Version | Supported |
| :--- | :--- |
| `0.1.x` | Yes |

## Security Model (v1.0)

- Kugada v1.0 is strictly **Read-Only** (`get`, `list`, `watch` only).
- Kugada never requests permissions to read Kubernetes `Secret` objects or `Secret.data`.
- Container images run as non-root (`uid: 65532`) on `distroless/static-debian12:nonroot` with `readOnlyRootFilesystem: true`.

## Reporting a Vulnerability

Please report security issues privately via **GitHub Security Advisories** (`Security → Advisories → Report a vulnerability`) rather than opening a public issue.
