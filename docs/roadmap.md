# Roadmap

What is planned, in the order it is likely to be done. A line here is a plan, not a promise; what is done is in the
[CHANGELOG](../CHANGELOG.md). The roadmap covers the next 12 months.

1. **Elastic Agent logs**: a parser for the agent's own log, with the lines it was made from and a test stand
   manifest, as for the other five shippers.
2. **Polling of the Elasticsearch API** for what a log cannot show: disk watermarks, ILM errors.
3. ~~More tests of `cmd/esror` and `internal/metrics`~~ Done on 2026-12-26: statement coverage of the module is 94.3 %
   (it was 60 % on 2026-12-20).
4. ~~Signed release tags and a signed `SHA256SUMS`~~ Done in 0.2.1 (2026-12-24). The release workflow does not yet check
   the signature of the tag.
5. **TLS for `/metrics`**: the flags `-metrics-tls-cert` and `-metrics-tls-key` are done (not released yet). The chart is done (a Secret mount, `scheme: https` and `tlsConfig` in the ServiceMonitor, `scheme: HTTPS` in the probes; not released yet). A run in a cluster with cert-manager was made on 2026-12-30 (see the README). To do: the release 0.3.0. The webhook that must not be `http` is done (not released yet).

Ideas and requests go to the [issues](https://github.com/zystem/esror/issues).
