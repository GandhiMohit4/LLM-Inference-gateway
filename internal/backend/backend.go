package backend

import (
	"sync"
	"time"
)

type Backend struct {
	Name string
	URL  string

	mu sync.Mutex

	ActiveRequests int
	MaxConcurrency int

	AverageTTFT time.Duration

	Healthy bool

	PrefixHits map[string]int
}

func New(name, url string, maxConcurrency int) *Backend {
	return &Backend{
		Name:           name,
		URL:            url,
		MaxConcurrency: maxConcurrency,
		Healthy:        true,
		PrefixHits:     make(map[string]int),
	}
}

func (handle *Backend) Acquire() bool {
	handle.mu.Lock()
	defer handle.mu.Unlock()

	if !handle.Healthy ||
		handle.ActiveRequests >= handle.MaxConcurrency {
		return false
	}

	handle.ActiveRequests++
	return true
}

func (handle *Backend) Release() {
	handle.mu.Lock()
	defer handle.mu.Unlock()

	if handle.ActiveRequests > 0 {
		handle.ActiveRequests--
	}
}

func (handle *Backend) Snapshot() (
	int, time.Duration, bool,
) {
	handle.mu.Lock()
	defer handle.mu.Unlock()

	return handle.ActiveRequests,
		handle.AverageTTFT,
		handle.Healthy
}

func (handle *Backend) RecordTTFT(ttft time.Duration) {
	handle.mu.Lock()
	defer handle.mu.Unlock()

	if handle.AverageTTFT == 0 {
		handle.AverageTTFT = ttft
		return
	}

	// Exponentially weighted moving average.
	handle.AverageTTFT = time.Duration(
		0.8*float64(handle.AverageTTFT) +
			0.2*float64(ttft),
	)
}

func (handle *Backend) RecordPrefixHit(hash string) {
	handle.mu.Lock()
	defer handle.mu.Unlock()

	handle.PrefixHits[hash]++
}

func (handle *Backend) HasPrefix(hash string) bool {
	handle.mu.Lock()
	defer handle.mu.Unlock()

	return handle.PrefixHits[hash] > 0
}
