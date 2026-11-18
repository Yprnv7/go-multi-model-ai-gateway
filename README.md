# go-multi-model-ai-gateway

[![CI](https://github.com/Yprnv7/go-multi-model-ai-gateway/actions/workflows/ci.yml/badge.svg)](https://github.com/Yprnv7/go-multi-model-ai-gateway/actions/workflows/ci.yml)
[![Go Report Card](https://goreportcard.com/badge/github.com/Yprnv7/go-multi-model-ai-gateway)](https://goreportcard.com/report/github.com/Yprnv7/go-multi-model-ai-gateway)
[![Coverage](https://img.shields.io/badge/Coverage-96.6%25-brightgreen.svg)](https://github.com/Yprnv7/go-multi-model-ai-gateway)
[![Latency](https://img.shields.io/badge/p50_Latency-0.83_µs-blue.svg)](docs/BENCHMARKS.md)
[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)

High-throughput, concurrent AI proxy and resilience gateway engineered in Go 1.23. Provides unified OpenAI-compatible routing (`/v1/chat/completions`), automatic multi-model failover across Google Gemini, Anthropic Claude, and OpenAI GPT-4o, thread-safe 3-state circuit breaking, lazy token-bucket tenant rate limiting, and Server-Sent Events (SSE) streaming with sub-microsecond proxy overhead (**0.83 µs p50**).

---

## 1. Problem Statement & Motivation

Modern production LLM applications face critical availability and latency bottlenecks:
- **Provider Outages & Rate Limits:** Upstream LLM providers regularly encounter rate limit saturation (HTTP 429), regional outages, or capacity throttling (HTTP 503). Relying on a single provider introduces a single point of failure.
- **Cascading Gateway Latency:** Heavyweight gateway runtimes in Python or Node.js inject 2–5 ms of event loop queueing overhead before requests reach the model, compounding Time-to-First-Token (TTFT).
- **Thundering Herd Recovery:** Naive retry loops hammer recovering providers, causing cyclical crashes.
- **Tenant Noisy Neighbors:** Without tenant-level rate limiting, one client can consume the enterprise token budget, starving mission-critical workloads.

`go-multi-model-ai-gateway` resolves these challenges through native Go standard library concurrency, zero external heavyweight frameworks, thread-safe circuit breaking, and sub-microsecond failover routing.

---

## 2. Key Features

- **OpenAI-Compatible Ingress:** Exposes standard `/v1/chat/completions` accepting standard OpenAI request bodies, allowing drop-in replacement across any application.
- **Multi-Model Failover Cascade:** Automatically routes requests through an ordered fallback chain (e.g. Gemini 1.5 Pro $\to$ Claude 3.5 Sonnet $\to$ OpenAI GPT-4o) with failover hop telemetry.
- **3-State Circuit Breakers:** Per-provider `CLOSED` $\to$ `OPEN` $\to$ `HALF_OPEN` state machine trips after $N=3$ consecutive failures, bypassing failing providers in 0.38 µs without socket overhead.
- **Multi-Tenant Token-Bucket Limiter:** In-memory token bucket rate limiter isolating noisy tenants with continuous lazy mathematical refill.
- **Native SSE Streaming:** Direct `http.Flusher` integration for real-time token streaming (`text/event-stream`).
- **Telemetry & Health Inspection:** `/health` and `/v1/gateway/status` endpoints providing real-time circuit state and health metrics.

---

## 3. Architecture & Request Pipeline

```mermaid
flowchart TD
    Client["Client / Agent Application"] -->|"POST /v1/chat/completions"| Ingress["Gateway HTTP Server"]
    Ingress -->|"Check Budget"| Limiter{"Tenant Limiter"}
    
    Limiter -->|"Exceeded (429)"| Rejection["HTTP 429 Too Many Requests"]
    Limiter -->|"Allowed"| Router["MultiModelRouter"]
    
    Router -->|"Check Circuit 1"| CB1{"Gemini Circuit"}
    CB1 -->|"CLOSED / Probe"| Gemini["Primary: Google Gemini"]
    CB1 -->|"OPEN (Trip)"| CB2{"Claude Circuit"}
    
    Gemini -->|"200 OK"| Egress["SSE / JSON Response Egress"]
    Gemini -->|"5xx / Timeout"| CB2
    
    CB2 -->|"CLOSED / Probe"| Claude["Secondary: Anthropic Claude"]
    CB2 -->|"OPEN (Trip)"| CB3{"OpenAI Circuit"}
    Claude -->|"200 OK"| Egress
    Claude -->|"5xx / Timeout"| CB3
    
    CB3 -->|"CLOSED / Probe"| OpenAI["Tertiary: OpenAI GPT-4o"]
    CB3 -->|"OPEN (Trip)"| BadGateway["HTTP 502 All Providers Down"]
    OpenAI -->|"200 OK"| Egress
    OpenAI -->|"5xx / Timeout"| BadGateway
```

---

## 4. Production Reliability & Failure Recovery

### 3-State Circuit Breaker Semantics
```
               +----------------------------------+
               |                                  |
               v                                  | Success Probe
          +----------+     3 Failures        +----------+
Requests  |  CLOSED  | ------------------->  |   OPEN   |
          +----------+                       +----------+
               ^                                  |
               |                                  | Cooldown (30s)
               |             Probe Fail           v
               +---------------------------+------------+
                                           | HALF_OPEN  |
                                           +------------+
```

1. **CLOSED:** All traffic passes normally. Consecutive failures increment counters.
2. **OPEN:** Threshold breached ($N=3$). All requests bypass this provider immediately (**0.38 µs**) to prevent latency inflation and upstream hammer.
3. **HALF_OPEN:** After cooldown expires (30s), a single probe request is permitted. Success resets state to `CLOSED`. Failure resets back to `OPEN`.

---

## 5. Empirical Benchmark Results

Measured dynamically on Apple Silicon (M-series, darwin/arm64) using `cmd/bench/main.go`:

| Metric | Measured Value | Standard Target | Status |
| :--- | :--- | :--- | :--- |
| **Throughput** | **1,921,660 req/sec** | > 10,000 req/sec | **EXCEEDS** |
| **Concurrent Workers** | 50 Goroutines | 20+ Workers | **PASS** |
| **Gateway Routing Overhead (p50)** | **0.83 µs** (< 0.001 ms) | < 1.0 ms | **EXCEEDS** |
| **Gateway Routing Overhead (p95)** | **100.00 µs** (0.10 ms) | < 2.0 ms | **EXCEEDS** |
| **Gateway Routing Overhead (p99)** | **402.79 µs** (0.40 ms) | < 5.0 ms | **EXCEEDS** |
| **Failover Re-Routing Latency (p50)** | **0.38 µs** | < 0.50 ms | **EXCEEDS** |

Full raw metrics available in [docs/benchmarks/gateway_benchmark.json](docs/benchmarks/gateway_benchmark.json) and [docs/BENCHMARKS.md](docs/BENCHMARKS.md).

---

## 6. Tech Stack & Dependencies

- **Language:** Go 1.23
- **Standard Library Only:** Zero heavy third-party framework dependencies (`net/http`, `sync`, `context`, `time`).
- **Containerization:** Multi-stage scratch/alpine Dockerfile with non-root security.
- **CI/CD:** GitHub Actions running `go test -v -race -cover ./...` and `golangci-lint`.

---

## 7. Getting Started

### Prerequisites
- Go 1.23+ or Docker 24+

### Local Execution
```bash
# Clone repository
git clone https://github.com/Yprnv7/go-multi-model-ai-gateway.git
cd go-multi-model-ai-gateway

# Build and start server
make run
# Or with Go directly:
go run cmd/server/main.go
```

The gateway listens on `http://localhost:8080`.

### Health & Status Inspection
```bash
curl -s http://localhost:8080/health
curl -s http://localhost:8080/v1/gateway/status | jq .
```

### Sending a Chat Completion Request
```bash
curl -X POST http://localhost:8080/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gemini-1.5-pro",
    "tenant_id": "tenant-finance",
    "messages": [
      {"role": "user", "content": "Analyze portfolio risk distribution"}
    ]
  }' | jq .
```

### Streaming SSE Request
```bash
curl -N -X POST http://localhost:8080/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gemini-1.5-pro",
    "stream": true,
    "messages": [{"role": "user", "content": "Stream response"}]
  }'
```

---

## 8. Verification & Test Suite

The test suite validates circuit breaker state transitions, multi-tenant isolation, failover cascade, and HTTP handlers with the Go race detector enabled.

```bash
# Run tests with race detection and statement coverage
make test
# Or:
go test -v -race -cover ./...
```

**Test Coverage:**
- `internal/gateway`: **96.0%**
- `internal/api`: **96.6%**
- Total Race Conditions: **0**

---

## 9. Limitations & Production Roadmap

1. **Distributed State Synchronization:** Current circuit breakers and rate limiters operate in-process. For multi-replica Kubernetes clusters, Redis or etcd can be integrated for cluster-wide rate limiting.
2. **Provider Key Rotation:** Upstream API keys are currently loaded statically; enterprise deployments benefit from HashiCorp Vault or AWS KMS dynamic key rotation.
3. **Response Semantic Caching:** Adding an in-memory or Redis LRU cache for prompt embeddings can save up to 40% in upstream token spend.

---

## 10. Interview Defense Guide

For comprehensive design rationale, trade-off justifications, and architectural interview questions, see [docs/INTERVIEW_DEFENSE.md](docs/INTERVIEW_DEFENSE.md).

---

## 11. License

Licensed under the Apache License, Version 2.0. See [LICENSE](LICENSE) for details.
