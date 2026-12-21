package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"llm-inference-gateway/internal/cache"
	"llm-inference-gateway/internal/limiter"
	"llm-inference-gateway/internal/metrics"
	"llm-inference-gateway/internal/scheduler"
)

const (
	maxRequestBodyBytes = 4 << 20 // 4 MB
	defaultTenantQuota  = int64(10000)
)

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ChatRequest struct {
	Model     string    `json:"model"`
	Messages  []Message `json:"messages"`
	MaxTokens int       `json:"max_tokens"`
	Stream    bool      `json:"stream"`
}

type Handler struct {
	Scheduler *scheduler.Scheduler
	Limiter   *limiter.Limiter
	Client    *http.Client
}

func NewHandler(sched *scheduler.Scheduler, rateLimiter *limiter.Limiter) *Handler {
	return &Handler{
		Scheduler: sched,
		Limiter:   rateLimiter,
		Client: &http.Client{
			Timeout: 0,
			Transport: &http.Transport{
				MaxIdleConns:          100,
				MaxIdleConnsPerHost:   20,
				IdleConnTimeout:       90 * time.Second,
				ResponseHeaderTimeout: 120 * time.Second,
			},
		},
	}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// 1. Read and parse the request with a size limit.
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBodyBytes))
	if err != nil {
		http.Error(w, "request body too large or unreadable", http.StatusRequestEntityTooLarge)
		return
	}

	req, err := parseRequest(body)
	if err != nil {
		http.Error(w, "invalid JSON payload", http.StatusBadRequest)
		return
	}

	// 2. Extract tenant ID.
	tenant := r.Header.Get("X-Tenant-ID")
	if tenant == "" {
		tenant = "default"
	}

	// 3. Estimate token consumption (input tokens + max_tokens).
	estimatedTokens := estimateTokens(req)

	// 4. Enforce per-tenant token rate limit via Redis.
	allowed, err := h.Limiter.Allow(r.Context(), tenant, estimatedTokens, defaultTenantQuota)
	if err != nil {
		http.Error(w, "rate limiter error", http.StatusInternalServerError)
		return
	}
	if !allowed {
		metrics.RateLimitRejected.WithLabelValues(tenant).Inc()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]string{
				"message": "Token rate limit exceeded",
				"type":    "rate_limit_error",
			},
		})
		return
	}

	// 5. Calculate system-prompt prefix hash.
	systemPrompt := getSystemPrompt(req.Messages)
	prefixHash := cache.HashSystemPrompt(systemPrompt)

	// 6. Select a backend and acquire a concurrency slot.
	selected := h.Scheduler.Select(prefixHash)
	if selected == nil {
		http.Error(w, "no healthy backend available", http.StatusServiceUnavailable)
		return
	}
	defer selected.Release()

	metrics.ActiveRequests.WithLabelValues(selected.Name).Inc()
	defer metrics.ActiveRequests.WithLabelValues(selected.Name).Dec()

	// 7 & 8. Forward request, stream response, and record metrics.
	start := time.Now()
	statusCode, err := h.forwardRequest(w, r, selected.URL, body, func(ttft time.Duration) {
		h.Scheduler.RecordTTFT(selected, ttft)
		metrics.TTFT.WithLabelValues(selected.Name).Observe(ttft.Seconds())
	})

	metrics.RequestDuration.WithLabelValues(selected.Name).Observe(time.Since(start).Seconds())
	metrics.RequestsTotal.WithLabelValues(selected.Name, strconv.Itoa(statusCode)).Inc()

	if err != nil && statusCode == 0 {
		http.Error(w, fmt.Sprintf("upstream error: %v", err), http.StatusBadGateway)
	}
}

func parseRequest(body []byte) (*ChatRequest, error) {
	var req ChatRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, err
	}
	return &req, nil
}

func getSystemPrompt(messages []Message) string {
	for _, msg := range messages {
		if msg.Role == "system" {
			return msg.Content
		}
	}
	return ""
}

// estimateTokens gives a rough conservative estimate (~4 chars per token) + max_tokens.
func estimateTokens(req *ChatRequest) int64 {
	var chars int
	for _, msg := range req.Messages {
		chars += len(msg.Content)
	}
	inputTokens := int64(chars / 4)
	if inputTokens < 1 {
		inputTokens = 1
	}
	reservedOutput := int64(req.MaxTokens)
	if reservedOutput <= 0 {
		reservedOutput = 256
	}
	return inputTokens + reservedOutput
}

func (h *Handler) forwardRequest(
	w http.ResponseWriter,
	r *http.Request,
	backendURL string,
	body []byte,
	onFirstByte func(time.Duration),
) (int, error) {
	start := time.Now()

	upstreamReq, err := http.NewRequestWithContext(
		r.Context(),
		http.MethodPost,
		backendURL+"/v1/chat/completions",
		bytes.NewReader(body),
	)
	if err != nil {
		return 0, err
	}
	upstreamReq.Header.Set("Content-Type", "application/json")

	resp, err := h.Client.Do(upstreamReq)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	for key, values := range resp.Header {
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}
	w.WriteHeader(resp.StatusCode)

	flusher, ok := w.(http.Flusher)
	if !ok {
		return resp.StatusCode, fmt.Errorf("streaming unsupported")
	}

	firstByte := true
	buffer := make([]byte, 32*1024)
	for {
		n, readErr := resp.Body.Read(buffer)
		if n > 0 {
			if firstByte {
				onFirstByte(time.Since(start))
				firstByte = false
			}
			if _, err := w.Write(buffer[:n]); err != nil {
				return resp.StatusCode, err
			}
			flusher.Flush()
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return resp.StatusCode, readErr
		}
	}

	return resp.StatusCode, nil
}
