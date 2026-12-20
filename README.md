# LLM-Inference-gateway
# Token- & KV-Cache-Aware LLM Inference Gateway

A lightweight, intelligent LLM inference gateway written in Go, designed to route OpenAI-compatible requests across multiple vLLM inference backends.

The gateway explores cache-aware request routing, backend load tracking, Time-To-First-Token (TTFT) monitoring, Redis-based tenant rate limiting, and HTTP streaming.


---

## 1. Project Overview

Traditional load balancers commonly use round-robin or least-connections routing. However, LLM inference workloads have different characteristics:

- Requests have different input and output token lengths.
- Prefill and decode workloads have different resource requirements.
- KV-cache locality can influence inference latency.
- Long-running generation requests occupy backend resources.
- Time-To-First-Token (TTFT) is an important performance metric.

This project implements an intelligent gateway that considers these characteristics when routing LLM inference requests.

### Key Objectives

- Build a concurrent reverse proxy in Go.
- Support OpenAI-compatible `/v1/chat/completions` requests.
- Implement system-prompt hashing for cache-affinity routing.
- Track active requests per inference backend.
- Track historical TTFT using an exponentially weighted moving average.
- Implement distributed tenant token rate limiting using Redis.
- Support HTTP Server-Sent Events (SSE) streaming.
- Expose Prometheus metrics.

---

## 2. Architecture

```text
                 LLM Clients
                      |
                      |
                      v
          +-----------------------+
          |   Inference Gateway   |
          |          Go           |
          +-----------------------+
                      |
          +-----------+-----------+
          |           |           |
          v           v           v
     Prefix Hash   Scheduler   Rate Limiter
                     |           |
                     |         Redis
                     |
          +----------+----------+
          |                     |
          v                     v
    vLLM Replica 1         vLLM Replica 2
    localhost:8001         localhost:8002
          |                     |
          +----------+----------+
                     |
                     v
              Streaming Response
                     |
                     v
                 LLM Client

          Prometheus Metrics
                 |
                 v
              /metrics
```

---

## 3. Technology Stack

| Technology | Purpose |
|---|---|
| Go | Gateway implementation |
| Redis | Distributed tenant rate limiting |
| HTTP | API communication |
| SSE | Streaming inference responses |
| Prometheus | Metrics instrumentation |
| vLLM | LLM inference backend |
| Docker | Redis development environment |

---

## 4. Project Structure

```text
llm-inference-gateway/
│
├── cmd/
│   └── gateway/
│       └── main.go
│
├── internal/
│   ├── api/
│   │   └── handler.go
│   │
│   ├── scheduler/
│   │   └── scheduler.go
│   │
│   ├── cache/
│   │   └── prefix.go
│   │
│   ├── limiter/
│   │   └── redis.go
│   │
│   ├── backend/
│   │   └── backend.go
│   │
│   └── metrics/
│       └── metrics.go
│
├── config/
│   └── backends.yaml
│
├── deployments/
│   ├── Dockerfile
│   └── kubernetes/
│
├── tests/
│
├── go.mod
├── go.sum
└── README.md
```

---

## 5. Implemented Components

### 5.1 Backend Registry

Implemented backend tracking with the following attributes:

- Backend name and URL.
- Maximum concurrent requests.
- Active request count.
- Backend health status.
- Average TTFT.
- Prompt-prefix affinity history.

Concurrency tracking uses Go mutexes to protect shared backend state.

### 5.2 System-Prompt Prefix Hashing

Implemented SHA-256 hashing of system prompts.

Example:

```text
System Prompt:
"You are a helpful assistant."

         |
         v

    SHA-256 Hash

         |
         v

  Prefix Fingerprint
```

Requests with identical normalized system prompts generate the same hash.

This fingerprint is used by the scheduler to prefer previously associated backends.

Note: This is gateway-side affinity tracking, not direct verification of vLLM KV-cache residency.

### 5.3 Intelligent Scheduler

Implemented a weighted scheduling algorithm based on:

1. Backend active request count.
2. Historical average TTFT.
3. Previously observed prompt-prefix affinity.
4. Backend health.
5. Maximum concurrency.

Scheduling formula:

```text
Score = 0.5 * Load
      + 0.2 * Latency
      - 0.3 * Cache Affinity
```

The backend with the lowest score is selected.

The scheduler also reserves backend concurrency before forwarding a request.

### 5.4 Redis-Based Tenant Rate Limiting

Implemented Redis-backed token-bucket rate limiting.

Features:

- Tenant-specific token quotas.
- Atomic Redis Lua execution.
- Token refill mechanism.
- Shared quota state across gateway instances.

Example:

| Tenant | Token Capacity |
|---|---:|
| customer-a | 10,000 |
| customer-b | 50,000 |
| customer-c | 100,000 |

Initial token consumption is estimated using input tokens plus reserved output tokens.

A production implementation will require tokenizer integration and actual usage reconciliation.

### 5.5 Prometheus Metrics

Implemented initial Prometheus instrumentation.

Metrics:

```text
gateway_requests_total

gateway_active_requests

gateway_ttft_seconds

gateway_request_duration_seconds

gateway_rate_limit_rejected_total
```

Metrics are designed to provide visibility into gateway traffic, backend utilization, latency, and rate-limit behavior.

### 5.6 OpenAI-Compatible API

Implemented request structures for:

```http
POST /v1/chat/completions
```

Supported request fields:

```json
{
  "model": "meta-llama/Llama-3.1-8B-Instruct",
  "messages": [
    {
      "role": "system",
      "content": "You are a helpful assistant."
    },
    {
      "role": "user",
      "content": "Explain Kubernetes."
    }
  ],
  "max_tokens": 512,
  "stream": true
}
```

The API component parses incoming JSON requests and extracts system prompts for scheduling.

### 5.7 HTTP Forwarding and SSE Streaming

Implemented the initial HTTP forwarding logic.

Capabilities:

- Forward requests to selected inference backends.
- Preserve response headers.
- Stream response chunks to clients.
- Flush response chunks without buffering the entire generation.
- Record initial response-byte latency.

Note: First-byte latency is not yet equivalent to true TTFT. Accurate TTFT measurement requires parsing SSE events and identifying the first generated content token.

### 5.8 Gateway Integration

Created the initial gateway entry point.

The main application initializes:

- Backend registry.
- Intelligent scheduler.
- Redis client.
- Prometheus instrumentation.
- HTTP server.

The gateway is designed to expose its API on port `8080` and metrics on `/metrics`.

---

## 6. Local Development Environment

Development environment:

- macOS
- Go
- Docker
- Redis

GPU hardware is not required to develop the gateway components.

Actual vLLM inference testing will require compatible inference infrastructure.

### Install Go dependencies

```bash
go mod tidy
```

### Start Redis

```bash
docker run -d \
  --name gateway-redis \
  -p 6379:6379 \
  redis:7-alpine
```

Verify Redis:

```bash
docker exec -it gateway-redis redis-cli ping
```

Expected:

```text
PONG
```

### Configure inference backends

File:

```text
config/backends.yaml
```

Example:

```yaml
backends:
  - name: vllm-1
    url: http://localhost:8001
    max_concurrency: 8

  - name: vllm-2
    url: http://localhost:8002
    max_concurrency: 8
```

---

## 7. Current Implementation Status

| Component | Status |
|---|---|
| Go project initialization | Implemented |
| Backend registry | Implemented |
| Backend concurrency tracking | Implemented |
| System-prompt hashing | Implemented |
| Intelligent scheduling algorithm | Implemented |
| TTFT EWMA tracking | Implemented |
| Redis client | Implemented |
| Redis token-bucket algorithm | Implemented |
| Prometheus metric definitions | Implemented |
| OpenAI-compatible request structures | Implemented |
| HTTP streaming forwarding | Initial implementation |
| Gateway entry point | Initial integration |
| End-to-end integration tests | Pending |
| Actual vLLM integration | Pending |
| Grafana dashboards | Pending |
| Kubernetes deployment | Pending |
| Benchmarking | Pending |

---

## 8. Known Limitations

The current implementation is a development-stage prototype.

The following improvements are required:

1. Implement and validate the complete dependency-injected API handler.
2. Add comprehensive unit and integration tests.
3. Add backend health checks.
4. Improve backend failure handling and request retries.
5. Implement accurate first-generated-token TTFT measurement.
6. Add tokenizer-based token estimation.
7. Reconcile estimated token reservations with actual usage.
8. Add persistent cache-affinity tracking across gateway replicas.
9. Add bounded request queues.
10. Add production-grade authentication and tenant validation.

---

## 9. Planned Development

### Phase 2 — Inference Backend Integration

- Deploy multiple vLLM replicas.
- Enable vLLM prefix caching.
- Connect the Go gateway to real inference endpoints.
- Validate streaming compatibility.
- Compare gateway affinity history with actual prefix-cache metrics.

### Phase 3 — Observability

- Deploy Prometheus scraping.
- Integrate with Grafana.
- Create TTFT dashboards.
- Monitor backend utilization.
- Track request throughput and rate-limit rejections.

### Phase 4 — Performance Benchmarking

Compare:

- Round-robin scheduling.
- Least-connections scheduling.
- Prefix-affinity-aware scheduling.

Measure:

- Average TTFT.
- p50, p95 and p99 TTFT.
- Requests per second.
- Tokens per second.
- Backend utilization.
- Prefix-cache hit rate.

### Phase 5 — Kubernetes Deployment

- Containerize the gateway.
- Deploy to Amazon EKS.
- Configure Kubernetes Services.
- Deploy Redis.
- Configure Prometheus ServiceMonitor.
- Integrate with ArgoCD.
- Implement horizontal gateway scaling.

---

## 10. Project Goals

The long-term objective is to develop a lightweight inference gateway that demonstrates practical knowledge of:

- LLM inference infrastructure.
- KV-cache locality and prefix caching.
- Intelligent request scheduling.
- Go concurrency.
- HTTP streaming and SSE.
- Distributed rate limiting.
- Prometheus observability.
- Kubernetes-based inference infrastructure.

---

## 11. Learning Outcomes

This project provides hands-on experience with software engineering and infrastructure challenges involved in operating multi-tenant LLM inference platforms.

It is intended to demonstrate practical engineering skills relevant to AI Infrastructure, Inference Infrastructure, Platform Engineering, and SRE roles.

**Status:** Active development.