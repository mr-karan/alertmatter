<a href="https://zerodha.tech"><img src="https://zerodha.tech/static/images/github-badge.svg" align="right" /></a>

# alertmatter

alertmatter receives Alertmanager webhooks and posts each alert to a Mattermost channel as one compact card.

## Example card

A firing `HostOutOfDiskSpace` alert ([`samples/disk_full_firing.json`](samples/disk_full_firing.json)) renders as an orange card:

```text
🟠 [FIRING · WARNING] HostOutOfDiskSpace — Host out of disk space

Disk is almost full (< 20% left)
Current Value: 19.10

Dashboard · Grafana · Alertmanager · Runbook

Host     web-prod-01 · web              Service  checkout-api
Disk     /var/lib/app (/dev/nvme1n1p1)   Started  2026-12-18 07:47 UTC (34m ago)
Receiver: team_web · Fingerprint: 9a3f1c7e
```

The card color follows the `severity` label: red for critical or unknown, orange for warning, blue for info, and green once the alert resolves.
Long decimals in the description are rounded.
The fields show the host, service, one context label (disk, cluster, database and so on) and when the alert started or how long it lasted.
The exact JSON sent to Mattermost for every sample is in [`testdata/`](testdata).

## Run

```bash
docker run -p 7777:7777 ghcr.io/mr-karan/alertmatter:latest \
  --addr=:7777 --webhook-url=https://mattermost.example.com/hooks/<id>
```

Release binaries are on the [releases page](https://github.com/mr-karan/alertmatter/releases).

| Flag | Default | |
|---|---|---|
| `--addr` | `:8080` | Listen address |
| `--webhook-url` | | Mattermost incoming webhook URL (required) |
| `--verbose` | `false` | Log each outgoing Mattermost payload |

`GET /healthz` returns `200 ok`. The server drains in-flight requests on SIGTERM.

## Alertmanager

```yaml
receivers:
  - name: mattermost
    webhook_configs:
      - url: http://alertmatter:7777/alert?channel=<channel-name>
```

The `channel` query parameter is required. A failed post to Mattermost returns 500, so Alertmanager retries it.

Try it with a sample:

```bash
curl -H 'Content-Type: application/json' --data-binary @samples/firing.json \
  'http://localhost:7777/alert?channel=production-alerts'
```

## Develop

```bash
make test    # go vet and go test -race
make lint    # golangci-lint
make build   # bin/alertmatter.bin
go test -run TestGoldenPayloads -update   # rewrite testdata/ after an intended format change
```
