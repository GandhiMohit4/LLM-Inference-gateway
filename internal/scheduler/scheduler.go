package scheduler

import (
	"math"
	"time"

	"github.com/GandhiMohit4/llm-inference-gateway/internal/backend"
)

type Scheduler struct {
	Backends []*backend.Backend
}

func New(backends []*backend.Backend) *Scheduler {
	return &Scheduler{
		Backends: backends,
	}
}

func (s *Scheduler) Select(
	prefixHash string,
) *backend.Backend {

	var selected *backend.Backend
	bestScore := math.MaxFloat64

	for _, b := range s.Backends {

		active, ttft, healthy := b.Snapshot()

		if !healthy {
			continue
		}

		if active >= b.MaxConcurrency {
			continue
		}

		load := float64(active) /
			float64(b.MaxConcurrency)

		ttftSeconds := ttft.Seconds()

		// Normalize TTFT against a 2-second reference.
		latency := ttftSeconds / 2.0

		if latency > 1 {
			latency = 1
		}

		// Prefer previously associated prefixes.
		cacheAffinity := 0.0

		if b.HasPrefix(prefixHash) {
			cacheAffinity = 1.0
		}

		score := 0.5*load +
			0.2*latency -
			0.3*cacheAffinity

		if score < bestScore {
			bestScore = score
			selected = b
		}
	}

	if selected == nil {
		return nil
	}

	if !selected.Acquire() {
		return nil
	}

	selected.RecordPrefixHit(prefixHash)

	return selected
}

func (s *Scheduler) RecordTTFT(
	b *backend.Backend,
	duration time.Duration,
) {
	b.RecordTTFT(duration)
}
