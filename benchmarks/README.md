# Language comparison benchmark

How the web layer of this project would behave in different languages.
Every candidate implements the **same three endpoints** against the **same
SQLite schema**, serving the **same HTML output**, hit by the **same Go load
generator** (70% `GET /` list render, 20% `GET /api/status/bench` JSON,
10% `POST /api/danmaku/bench` insert), 64 concurrent connections, 2s warmup,
10s measurement. Machine: Windows 11, AMD64.

Servers live in `servers/` (go, go-tuned, bun `*.ts`, node `.mjs`, python
Flask). Orchestrator: `pwsh benchmarks/run_bench.ps1`.

## Results (10-second run, concurrency 64)

| Server | Startup | Idle RSS | Busy RSS | Throughput | p50 | p95 | p99 | Runtime size |
|---|---|---|---|---|---|---|---|---|
| **Go** (app config: 1 SQLite conn + html/template) | 240 ms | **12.8 MB** | 27.9 MB | 6,569 req/s | 6.8 ms | 28.7 ms | 43.7 ms | **19.2 MB single exe** |
| **Go tuned** (WAL pool + prepared stmts + string build) | 428 ms | 56.3 MB | 69.4 MB | 10,655 req/s | **3.4 ms** | 14.9 ms | 35.1 ms | 19.2 MB single exe |
| **Bun** (Bun.serve + bun:sqlite) | **220 ms** | 17.8 MB | 34.3 MB | **11,640 req/s** | 5.4 ms | **7.8 ms** | **10.0 ms** | 155 MB runtime + KB script |
| **Node 24** (node:http + node:sqlite) | 219 ms | 49.9 MB | 82.4 MB | 8,776 req/s | 7.2 ms | 9.9 ms | 11.6 ms | 89.6 MB + KB script |
| **Python + Flask** (threaded dev server) | 469 ms | 39.0 MB | 41.3 MB | 299 req/s | 213.7 ms | 262.3 ms | 279.3 ms | Python install + Flask packages |

Notes:
- Errors were 0 in every run; the danmaku insert share means every server also
  handled ~1k+ writes/s (Bun/Go-tuned/Node) during the window.
- The Go row uses the *actual* configuration of this app (single-writer
  connection for SQLite locking safety). It wins on idle memory (12.8 MB) and
  deployment simplicity, at the cost of tail latency. The tuned row shows what
  the same language does when optimised like the JS servers are out of the box.
- Working-set numbers vary run to run (first run of `go` showed 59.8 MB idle);
  treat them as orders of magnitude, not constants.

## Takeaways

1. **Python/Flask is ~30-40x slower** than everything else here and its
   concurrency penalty shows clearly (p50 214 ms at 64 clients). Fine for a
   demo, painful under any real load.
2. **Bun is the raw-speed winner** in this test (highest RPS, tightest tail),
   with tiny memory for a JS runtime - but it ships a 155 MB executable and the
   Windows port is younger.
3. **Go hits the sweet spot for this project**: 12.8 MB idle, one 19 MB binary
   with zero runtime, millisecond scheduling of background goroutines, and
   throughput that is far beyond what a video-to-text site needs (the real
   bottleneck is ffmpeg/whisper/DeepSeek latency, not HTTP).
4. **Node 24** is a solid middle ground now that `node:sqlite` is built in.
5. **Rust / C++ were not benchmarked** (no MSVC toolchain on this machine);
   published comparisons of axum + rusqlite put them in the Bun/Go-tuned
   performance class for this workload, at a much higher build-time and
   code-complexity cost - not worth it for a CRUD-style video site.

## Reproduce

```powershell
pwsh benchmarks/run_bench.ps1    # builds servers + loadgen, runs 5 scenarios
```

Runtime sizes measured for: `go-server.exe` 19.2 MB, `bun.exe` 155 MB,
`node.exe` 89.6 MB, `python.exe` + site-packages (Flask SQLite etc.).
