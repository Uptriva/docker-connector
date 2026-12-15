# docker-connector

Bridge Docker hosts into [Uptriva](https://uptriva.com): one container with the socket mounted, telemetry flowing a minute later. No host installer, no agent binary, no root setup.

A small single-binary adapter that reads the Docker API (container inventory, per-container resource stats, lifecycle events, optionally logs) and pushes it outbound: to Uptriva's ingest, to any HTTP webhook, or to a Prometheus `/metrics` endpoint.

## Why

Docker-native environments expect everything to be a container. Machines where installing host-level software is impossible or unwanted (NAS appliances, managed container hosts, shared boxes) still deserve monitoring. The connector runs as a container itself, needs nothing beyond read-only access to the socket it is already next to, and never touches the host.

With the prometheus output enabled it is also useful without Uptriva: a compact per-container metrics exporter.

## What it collects

| Category | Source | Default |
|---|---|---|
| Container inventory (state, health, compose project/service, labels) | `containers/json` | every 60s |
| Per-container stats (cpu, memory, network, block io, pids) | `containers/:id/stats` | every 30s |
| Lifecycle events (start, die, kill, oom, health status) | `events` stream | live |
| Container logs | `containers/:id/logs` follow | **off** by default, bounded stream count |

Read-only against the Docker API: the connector never starts, stops, restarts or removes anything, executes no commands and opens no inbound control channel.

## Run it

```bash
cd deploy
cp config.yaml.example config.yaml
# paste your conn_ token from the Uptriva connection hub (type: docker) into config.yaml or export UPTRIVA_TOKEN
export DOCKER_GID=$(stat -c %g /var/run/docker.sock)
docker compose up -d
```

The `DOCKER_GID` export matters: the image runs as a non-root user, and the docker socket is group-owned by `docker` with a group id that varies between hosts. The compose file adds that group to the container so the connector can read the socket while staying unprivileged.

The compose file ships hardened: read-only root filesystem, all capabilities dropped, no-new-privileges, metrics bound to localhost.

Or a plain `docker run`:

```bash
docker run -d --name uptriva-docker \
  --restart unless-stopped \
  --group-add $(stat -c %g /var/run/docker.sock) \
  -v /var/run/docker.sock:/var/run/docker.sock:ro \
  -v $PWD/config.yaml:/etc/docker-connector/config.yaml:ro \
  -e UPTRIVA_TOKEN=conn_your_token_here \
  ghcr.io/uptriva/docker-connector:latest
```

Remote Docker hosts work too: set `docker.host` to `tcp://host:2376` with the TLS client certs in `docker.tls`.

## Self-update

The connector watches its own GitHub releases and updates itself in place: it downloads the binary for its platform, verifies it against the release `checksums.txt`, swaps it atomically next to the running binary (keeping a `.bak` rollback copy) and restarts. If the new binary fails to start twice in a row the previous one is restored automatically.

The compose file mounts a small named volume at `/connector/bin` so the updated binary persists across container restarts and recreation; pulling a newer image always wins over the volume copy. Bare binary installs update directly on disk.

```yaml
update:
  enabled: true        # set false to pin the running version
  interval_hours: 6    # release check cadence
```

## Outputs

Enable any combination; every batch fans out to all enabled outputs.

| Output | What it does |
|---|---|
| `uptriva` | Bulk-ingests stats, events, logs and inventory. Auth via a scoped `conn_` token: ingest-only, revocable |
| `webhook` | POSTs JSON batches to any HTTP endpoint with custom headers |
| `prometheus` | Serves `/metrics` with per-container cpu/memory/network/io and event counters |

### Prometheus metrics

```
docker_container_cpu_percent{name,image}
docker_container_memory_bytes{name,image}
docker_container_memory_limit_bytes{name,image}
docker_container_memory_percent{name,image}
docker_container_net_rx_bytes{name,image}
docker_container_net_tx_bytes{name,image}
docker_container_block_read_bytes{name,image}
docker_container_block_write_bytes{name,image}
docker_container_pids{name,image}
docker_container_events_total{host,action}
```

## What it deliberately does not do

The socket cannot see the host, and that separation is the point. Disk usage, SMART health, systemd states, failed SSH attempts: that is host territory, and host territory belongs to the [Uptriva agent](https://github.com/uptriva/uptriva-agent). Run both if you want both layers; neither duplicates the other.

## Configuration

See `config.example.yaml`. Notable knobs:

- `collect.logs`: off by default. Container stdout is the heaviest data class; enable with `max_streams` bounding concurrency and `include`/`exclude` name patterns keeping noise out
- `docker.tls`: only for remote TCP daemons; the unix socket needs no TLS
- `collect.stats.interval_seconds`: 30s default; CPU percentages are computed across scrape intervals, so the very first sample reports zero

## Security posture

- Socket mounted read-only; the connector holds no write intent regardless
- Runs as non-root with a read-only root filesystem, all capabilities dropped
- Keep in mind what socket access means: anyone with the docker socket can theoretically control the daemon. The connector itself never uses that power, but treat the socket mount as what it is, root-equivalent on the host, and only run images you trust with it. This image is exactly this source code, nothing else.

## Building

```bash
CGO_ENABLED=0 go build -o docker-connector ./cmd/connector
```
