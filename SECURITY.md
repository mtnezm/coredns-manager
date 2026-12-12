# Security policy

## Reporting a vulnerability

Please report vulnerabilities privately through GitHub: **Security → Report a vulnerability** on this
repository. Do not open a public issue. You should get an answer within a week; fixes are released as a new
image (`ghcr.io/mtnezm/coredns-manager`) and noted in the release.

## Supported versions

Only the latest release / `latest` image is supported.

## Hardening notes

- Every session starts read-only; changes need the `editor` role and an explicit Edit mode, and go through a
  diff review. All changes, sign-ins and mode switches are in the audit log.
- Local passwords are hashed with argon2id; sign-in is rate-limited per client address and per username. Only
  `trustedProxies` (default: loopback) may set the client address through `X-Forwarded-For`; list your reverse
  proxy there, and nothing else.
- Corefiles are validated without resolving file imports or environment placeholders, so configuration content
  can never make the app read its own files or environment.
- The image is distroless, runs as a non-root user and needs no capabilities. Give the app the least access it
  needs: a Gitea token limited to the config repositories, the Kubernetes Role in `deploy/kubernetes`, and a
  read-only Docker socket proxy instead of the raw socket.
