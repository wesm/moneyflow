# Paths and web access

Choose where Moneyflow stores your profiles and how to expose `moneyflow web` safely over a
private network.

## Data directory

Profiles live in `~/.moneyflow`. Set `MONEYFLOW_HOME` to store them in another directory,
separate from any Python Moneyflow data. Pass `--profile NAME_OR_ID` to bypass the profile
selector. See [Profiles, storage, and refresh](caching.md) for the folder layout and backups,
and [Command reference](../reference/cli.md#moneyflow-web) for every `moneyflow web` flag.

## Serve `moneyflow web` over a private network

```bash
moneyflow web --open=false
```

By default, `moneyflow web` listens on `127.0.0.1:8080`. It has no built-in user login, and
binding a non-loopback `--listen` address prints a warning at startup. To reach Moneyflow from
another machine, restrict access at the network layer (such as a private VPN) or place an
authenticated TLS reverse proxy in front of it. Never expose it directly to the public internet.

Example path-preserving reverse proxy with Caddy:

```bash
moneyflow web --open=false --listen 127.0.0.1:8080 \
  --base-path /moneyflow/ --external-url https://moneyflow.example.invalid/moneyflow/
```

```caddyfile
moneyflow.example.invalid {
    handle /moneyflow/* {
        reverse_proxy 127.0.0.1:8080
    }
}
```

Replace the example hostname and configure authentication or network controls separately.
Preserve the full `/moneyflow/` prefix; do not strip it. When `--external-url` is set,
mutations are accepted only from that canonical origin (direct loopback reads remain available
for diagnostics).

Omit query strings from proxy access logs: Moneyflow URLs carry search and filter parameters
that may contain financial terms. For MCP over HTTP, see
[Authenticated HTTP](../guide/mcp.md#authenticated-http).

## Python configuration files

Go Moneyflow does not read Python's `config.yaml`, category YAML files, encrypted cache, or
default-provider settings. See [Moving from Python to Go](../getting-started/transition.md).
