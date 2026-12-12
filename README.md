# coredns-manager

A web UI to view and change [CoreDNS](https://coredns.io) configurations across several servers, without
taking them over: each server keeps its existing configuration and the way it gets deployed.

- **Sources** are where a configuration lives. The app edits them.
- **Instances** are the running CoreDNS servers. The app only observes them: health, readiness, Prometheus
  metrics, the config they actually run, zone serials and logs.

| Source type | Where the config lives | How a change is delivered |
|---|---|---|
| `gitea` | a git repository (Gitea/Forgejo API) | a commit on the branch; your CI validates and deploys it, its runs are shown live |
| `kubernetes` | a ConfigMap (e.g. kubeadm's `kube-system/coredns`) | ConfigMap update; the app waits for every pod to reload and reverts on failure |
| `local` | a directory on the same host | file write; the app waits for the reload and reverts on failure |

## Features

- **Hand-written files stay hand-written.** The Corefile parser is lossless: edits are splices of the original
  text, so comments, section headers, tabs and ordering survive. Structured editors for `hosts` entries
  (grouped by your `# Section` comments) and query logging; a raw editor (CodeMirror) for everything else.
- **Diff review for every change**, generated commit messages, history and one-click rollback.
- **"Is it applied?"** CoreDNS's reload plugin exports `coredns_reload_version_info`, a SHA512 of the parsed
  Corefile. The app computes the same hash from the source, so each instance shows whether it runs the current
  configuration. Zone files are checked with SOA queries.
- **Validation before writing** with CoreDNS's own parser and the list of plugins compiled into the official
  image (typos and unknown plugins are rejected). Zone files are parsed and their SOA serial is bumped
  automatically.
- **Query log level per server block** (off / errors / errors + NXDOMAIN / all) and `debug` toggle. CoreDNS has
  no runtime log level, so this is a config change like any other. It also flags `log error`, which is not a
  class filter: it only logs queries under the zone `error.`.
- **Live logs** from the local Docker daemon (or a read-only socket proxy), the Kubernetes API, or Loki, with
  level/rcode/regex filters.
- **Metrics**: queries/s, cache hit rate, latency, rcodes, query types, upstreams, per instance or pod.
- **Read-only by default.** Editors switch to Edit mode explicitly; it ends after inactivity.
- **Auth**: local accounts (argon2id) and OIDC (Authentik, Keycloak, ...); roles `viewer` < `editor` < `admin`
  mapped from OIDC groups at every sign-in. Audit log of sign-ins, mode switches and changes.
- Single static binary with the UI embedded; ~27 MB distroless image for amd64 and arm64.

## Quick start

```sh
docker run -d --name coredns-manager -p 127.0.0.1:8090:8080 \
  -v $PWD/config.yaml:/etc/coredns-manager/config.yaml:ro \
  -v cdm-data:/data -e ADMIN_PASSWORD='change-me-please' \
  ghcr.io/mtnezm/coredns-manager:latest
```

Configuration reference: [config.example.yaml](config.example.yaml). Deployment examples:

- [deploy/docker-compose](deploy/docker-compose): next to a CoreDNS container, managing its config directory.
- [deploy/kubernetes](deploy/kubernetes): in a cluster, managing the cluster DNS ConfigMap (least-privilege RBAC).
- [deploy/alloy](deploy/alloy): ship a remote CoreDNS container's logs to Loki for the log viewer.

### Requirements on the CoreDNS side

- `reload` plugin, so changes are picked up (and confirmed through the config hash).
- `prometheus` (metrics, config hash), `health` and optionally `ready`, reachable from the app.
- For git sources: a CI pipeline that deploys the repository (the app commits, it never touches the servers).

### Lost admin password

```sh
docker exec -e CDM_NEW_PASSWORD='...' coredns-manager /coredns-manager -config /etc/coredns-manager/config.yaml -reset-password admin
```

## Development

```sh
go test ./...
cd web && npm ci && npm run dev    # Vite dev server, proxies /api to 127.0.0.1:18090
go run ./cmd/coredns-manager -config config.local.yaml   # with listen: 127.0.0.1:18090, auth.secureCookies: false
```

The Docker build compiles the UI, embeds it in the Go binary and runs the tests.

## License

[MIT](LICENSE)
