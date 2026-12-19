![Probegrid](assets/cover.svg)

[![CI](https://github.com/escloseeysss/probegrid/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/escloseeysss/probegrid/actions/workflows/ci.yml)

Run HTTP smoke tests after a deployment and fail the CI job if any endpoint breaks its contract.

## Try it locally

With Go 1.25 or newer, run the embedded demo. It starts a temporary server on loopback and checks three routes. No external services or Go dependencies are needed.

```sh
make build
./probegrid -demo
```

```text
CHECK       HTTP   WANT   TIME   RESULT
readiness   200    200    0ms    PASS
metrics     401    401    0ms    PASS
login       302    302    0ms    PASS

3/3 checks passed
```

A successful rollout should keep protected metrics private. The demo treats a `200` on `/metrics` as a failure. It also checks the first response from `/login` without following the redirect.

## Check a deployment

Copy [examples/checks.json](examples/checks.json) to `checks.local.json` and replace the URLs with endpoints you control.

```json
[
  {"name": "readiness", "url": "http://127.0.0.1:8080/ready", "contains": "status=ready", "timeout": "750ms"},
  {"name": "metrics", "url": "http://127.0.0.1:8080/metrics", "expect": 401},
  {"name": "login", "url": "http://127.0.0.1:8080/login", "expect": 302}
]
```

```sh
./probegrid checks.local.json
./probegrid -workers 2 -timeout 5s -json - < checks.local.json > report.json
```

The second command gives readiness 750 ms and the other two endpoints 5 seconds each. A check’s `timeout` overrides `-timeout`, which defaults to 3 seconds. The clock starts when a worker picks up the check and covers the GET and any body match.

Up to four checks run at once by default, with a configurable limit of 1–64. Results stay in input order.

| Field | Rule |
| --- | --- |
| `name` | Unique, up to 40 ASCII letters, digits, dots, underscores or hyphens. Start with a letter or digit. |
| `url` | Absolute HTTP or HTTPS URL without embedded credentials or fragments. |
| `expect` | Exact status from 200 to 599. Defaults to 200. |
| `contains` | Optional case-sensitive substring in the first 64 KiB of the body. |
| `timeout` | Optional positive duration string, such as `"750ms"` or `"5s"`. |

Use trusted configuration files only. The runner can reach private endpoints. Reports omit URLs and response bodies.

## CI behavior

The binary exits with **0** when all checks pass, **1** when a check fails and **2** for usage, configuration or I/O errors. JSON reports contain a `passed` count and a `results` array. A status of `0` means no HTTP response was received.

Run `make check` for formatting, vet and race-enabled tests.
