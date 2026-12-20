package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
)

var (
	RequestsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "gateway_requests_total",
			Help: "Total gateway requests",
		},
		[]string{"backend", "status"},
	)

	ActiveRequests = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "gateway_active_requests",
			Help: "Currently active requests",
		},
		[]string{"backend"},
	)

	TTFT = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "gateway_ttft_seconds",
			Help:    "Time to first token",
			Buckets: prometheus.DefBuckets,
		},
		[]string{"backend"},
	)

	RequestDuration = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name: "gateway_request_duration_seconds",
			Help: "Total request duration",
		},
		[]string{"backend"},
	)

	RateLimitRejected = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "gateway_rate_limit_rejected_total",
			Help: "Rate limited requests",
		},
		[]string{"tenant"},
	)
)

func Init() {
	prometheus.MustRegister(
		RequestsTotal,
		ActiveRequests,
		TTFT,
		RequestDuration,
		RateLimitRejected,
	)
}
