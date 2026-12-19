# How to expose Prometheus metrics

Set `metrics.listen` (for example `127.0.0.1:9877`) to serve Prometheus metrics
on `/metrics`; it is off by default and needs a restart to change. The metrics
are listed in the [metrics reference](../reference/metrics.md).

## Hardening

Only `GET` and `HEAD` on `/metrics`, with request timeouts and a header size
cap. The unit allows loopback traffic only. An address other than loopback is
refused at startup unless TLS is on (`tls_cert_file` and `tls_key_file`) and
scrapers prove who they are with `metrics.token_file` or `tls_client_ca_file`.

With a token, scrapers must send `Authorization: Bearer <token>` (Prometheus:
`authorization.credentials_file`). The file must be `chmod 640`, hold 16
characters or more, and live outside `/home`.

Exposing it on a VLAN also means adding that network to `IPAddressAllow` in a
drop-in (`sudo systemctl edit niflheimd`): `niflheimd install` rewrites the unit
itself, so a change made there is lost on upgrade.

## TLS

TLS (Go standard library, TLS 1.2 minimum) is on once `tls_cert_file` and
`tls_key_file` are set; the key must not be readable by others. Adding
`tls_client_ca_file` makes scrapers present a certificate signed by that CA
(mutual TLS), which replaces the token as the proof of identity. Certificates
are read at startup: renewing one needs a restart.

```yaml
metrics:
  listen: "10.20.0.5:9877"
  token_file: "/etc/niflheimd/metrics.token"   # or tls_client_ca_file
  tls_cert_file: "/etc/niflheimd/metrics.crt"
  tls_key_file: "/etc/niflheimd/metrics.key"
```

Prometheus side: `scheme: https`, `tls_config.ca_file`, and for mutual TLS
`cert_file` and `key_file`.
