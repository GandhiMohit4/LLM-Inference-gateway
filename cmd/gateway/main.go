package main

import (
	"log"
	"net/http"
	"os"

	"github.com/prometheus/client_golang/prometheus/promhttp"

	"llm-inference-gateway/internal/api"
	"llm-inference-gateway/internal/backend"
	"llm-inference-gateway/internal/limiter"
	"llm-inference-gateway/internal/metrics"
	"llm-inference-gateway/internal/scheduler"
)

func main() {
	// 1. Initialize and register Prometheus metrics.
	metrics.Init()

	// 2. Connect to Redis
	redisAddr := os.Getenv("REDIS_ADDR")
	if redisAddr == "" {
		redisAddr = "localhost:6379"
	}
	rateLimiter := limiter.New(redisAddr)

	// 3. Register vLLM backends.
	backends := []*backend.Backend{
		backend.New("vllm-A", "http://localhost:8001", 8),
		backend.New("vllm-B", "http://localhost:8002", 8),
	}

	// 4. Create the scheduler and HTTP chat handler.
	sched := scheduler.New(backends)
	chatHandler := api.NewHandler(sched, rateLimiter)

	// 5. Configure HTTP routes.
	mux := http.NewServeMux()
	mux.Handle("/v1/chat/completions", chatHandler)
	mux.Handle("/metrics", promhttp.Handler())
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	// 6. Start the gateway server.
	addr := ":8080"
	log.Printf("LLM inference gateway listening on %s (redis=%s)", addr, redisAddr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatalf("server failed: %v", err)
	}
}
