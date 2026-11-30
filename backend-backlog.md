# Backend backlog

The backend companion to [low-level-backlog.md](low-level-backlog.md). Ids in the "Builds on" column that aren't from this file (A*, B*, C*) refer to projects there.

---

## Track N: Network protocols (L4–L7)

| # | Project | What you build | Fundamental angle | Builds on |
|---|---|---|---|---|
| N1 | **DNS resolver, recursive** | Start at the root hints and follow referrals, then add a cache with TTLs, CNAME chasing, and a fallback to TCP when a reply is truncated. Stretch: validate DNSSEC signatures | Binary wire formats, name compression, how lookups move down the delegation chain | A10 |
| N2 | **HTTP/1.1 server from `net.Conn` up** | Keep-alive, pipelining, chunked encoding, `Expect: 100-continue`, slowloris defense, graceful drain | Framing ambiguity and request smuggling (CL vs TE) | B13 |
| N3 | **HTTP/2 from the RFC** | Frame codec, HPACK (static + dynamic table + Huffman), stream state machine, flow-control windows. Interop-test with `curl --http2` and `h2spec` | Multiplexing, head-of-line blocking that moves from HTTP down into TCP, per-stream backpressure | go-backpressure |
| N4 | **gRPC over your own HTTP/2** | Length-prefixed messages, trailers carrying status, deadlines propagated through `grpc-timeout`, streaming RPCs | What gRPC is underneath: HTTP/2 framing plus a few conventions | N3 |
| N5 | **TLS 1.3 handshake by hand** | Run ECDHE + HKDF key schedule + record layer yourself, using only `crypto/*` primitives; talk to a real server | Key derivation, transcript hashes, why 1-RTT, and why 0-RTT data can be replayed | A5 |
| N6 | **QUIC, minimal** | Initial packet protection, a single stream, ACK frames, loss detection; then measure head-of-line behaviour against N3 | Moving transport into userspace, connection IDs, migration | C13, A15 |
| N7 | **WebSocket + pub/sub fan-out** | RFC 6455 framing and masking, ping/pong, then a 100k-connection fan-out server; measure memory per connection | Connection density, slow-consumer handling | C2 |
| N8 | **Postgres wire-protocol server** | Speak the startup/auth (SCRAM)/simple/extended query protocol so `psql` connects to your own server (backed by an in-memory table or the B15 KV) | Stateful protocols, prepared statements, portals | B15 |
| N9 | **L7 proxy / mini-Envoy** | Routing, active and passive health checks, retries with budgets, outlier ejection, P2C load balancing, hot config reload | Load balancing at the request level instead of per packet, and how retry storms start | A6, A8 |

---

## Track R: Distributed systems

| # | Project | What you build | Fundamental angle | Builds on |
|---|---|---|---|---|
| R1 | **Raft** | Leader election, log replication, snapshots, membership changes; linearizable KV on top (ReadIndex/lease reads) | Consensus, the safety vs liveness split | B8 |
| R2 | **Linearizability checker** | Porcupine/Knossos-style history checker plus a Jepsen-lite nemesis (partitions via C3 netns, clock skew, kills) | How to *prove* your system is broken | B17 |
| R3 | **Dynamo-style KV** | Consistent hashing with vnodes, sloppy quorums, hinted handoff, vector clocks, Merkle-tree anti-entropy | Availability-first design, conflict resolution | B15 |
| R4 | **SWIM membership + gossip** | Failure detection with indirect probes, suspicion, piggybacked dissemination | Detecting failures with probabilistic messaging | R3 |
| R5 | **Partitioned log (mini-Kafka)** | Segment files + sparse index, `sendfile` consumers, consumer groups with rebalancing, idempotent producer | Logs as the core abstraction, zero-copy reads | C1, B8 |
| R6 | **Lease / lock service** | Chubby/etcd-like: sessions, leases, fencing tokens, watches | Why distributed locks need fencing | R1 |
| R7 | **Distributed transactions** | 2PC with a coordinator recovery log, then Percolator-style MVCC transactions over R1 using a timestamp oracle | Atomic commit, blocking, how MVCC extends across nodes | R1 |
| R8 | **CRDTs + collaborative editor** | G-counter → OR-set → sequence CRDT (RGA); sync over N7 WebSockets | Coordination-free convergence | N7 |

---

## Track S: Application archetypes (the "standard backend shapes")

| # | Project | What you build | Fundamental angle | Builds on |
|---|---|---|---|---|
| S1 | **Postgres-backed job queue** | `SKIP LOCKED`, visibility timeouts, retries with backoff, DLQ, unique jobs, a transactional enqueue | The most common backend pattern; "exactly once" in practice | — |
| S2 | **Ledger / payments service** | Double-entry ledger, idempotency keys, a saga across external calls, reconciliation | Correctness under retries; money-shaped invariants | S1 |
| S3 | **Webhook delivery system** | Fan-out, per-tenant fairness, retries with jitter, signatures, circuit breaking per endpoint | Isolating noisy tenants | S1, O2 |
| S4 | **Memcached-compatible cache** | Slab allocator, LRU per slab class, plus a client with consistent hashing and stampede protection (single-flight, early expiry) | Cache invalidation, thundering herds (B4 in a real product) | B4, B13 |
| S5 | **S3-compatible object store** | SigV4, multipart upload, Reed-Solomon erasure coding across nodes, a background scrubber | Durability math, large-object streaming | N2 |
| S6 | **Stream processor** | Event-time windows, watermarks, keyed state, checkpointing with Chandy-Lamport barriers | Time and state in streaming (Flink's core ideas) | R5 |
| S7 | **Metrics TSDB + PromQL subset** | Scrape, a head block, Gorilla compression, `rate()`/`histogram_quantile` | Why `rate` is subtle; how compressing time series works | B15 |
| S8 | **Durable workflow engine** | Temporal-like: event-sourced workflow history, deterministic replay, timers | Event sourcing, determinism constraints | B9, S1 |
| S9 | **OAuth2/OIDC provider** | Auth code + PKCE, JWT signing + JWKS rotation, refresh token rotation | The auth flows every backend touches | N5 |

---

## Track O: Reliability and performance patterns

| # | Project | What you build | Fundamental angle | Builds on |
|---|---|---|---|---|
| O1 | **Load generator done right** | Open-loop, wrk2-style, with correction for coordinated omission and HDR histograms | Why most latency benchmarks are wrong | — |
| O2 | **Resilience library** | Deadlines, retry budgets, hedged requests, circuit breaker, bulkheads | Tail latency at scale | O1 |
| O3 | **Adaptive load shedding** | Concurrency limits via Gradient/Vegas (Netflix concurrency-limits), CoDel queueing | Little's law, queueing theory in practice | go-backpressure |
| O4 | **Distributed rate limiter** | GCRA, sliding window, token bucket in Redis vs local + gossip sync | Accuracy vs coordination cost | A12, R4 |
| O5 | **Zero-downtime deploys** | Graceful shutdown, connection draining, socket handoff via `SO_REUSEPORT`/fd passing, readiness gating | What "rolling update" needs from the app | N2, C6 |

---

## Projects that build on each other

- **Protocol stack:** N2 → N3 → N4 → N5 → N6. HTTP/1 to QUIC, all hand-built.
- **Consensus:** R1 → R6 → R7 → R2. A Raft-replicated transactional KV that you then try to break with Jepsen-style tests.
- **Data pipeline:** R5 → S6 → S7. From log to stream processing to metrics.
- **Async work:** S1 → S3 → S8 → S2. From a job queue to durable workflows and money.
- **Edge / traffic:** N2 → N9 → O2 → O3 → O4. A proxy that degrades gracefully under load.
- **Measure first:** O1 is the harness for benchmarking everything else here (N2/N3, N9, R5, S4).
