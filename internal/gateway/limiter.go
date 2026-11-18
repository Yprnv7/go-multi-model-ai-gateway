package gateway

import (
	"sync"
	"time"
)

// tokenBucket implements an in-memory leaky token bucket algorithm.
type tokenBucket struct {
	capacity   float64
	tokens     float64
	refillRate float64 // tokens per second
	lastUpdate time.Time
}

func (tb *tokenBucket) consume(cost float64) bool {
	now := time.Now()
	elapsed := now.Sub(tb.lastUpdate).Seconds()
	tb.tokens = tb.tokens + elapsed*tb.refillRate
	if tb.tokens > tb.capacity {
		tb.tokens = tb.capacity
	}
	tb.lastUpdate = now

	if tb.tokens >= cost {
		tb.tokens -= cost
		return true
	}
	return false
}

// TenantLimiter provides concurrent rate-limiting isolation across multiple tenants.
type TenantLimiter struct {
	mu              sync.RWMutex
	buckets         map[string]*tokenBucket
	defaultCapacity float64
	defaultRefill   float64
}

// NewTenantLimiter initializes the multi-tenant limiter.
func NewTenantLimiter(defaultCapacity, defaultRefill float64) *TenantLimiter {
	return &TenantLimiter{
		buckets:         make(map[string]*tokenBucket),
		defaultCapacity: defaultCapacity,
		defaultRefill:   defaultRefill,
	}
}

// Allow checks if the specified tenant has available token budget.
func (tl *TenantLimiter) Allow(tenantID string) bool {
	tl.mu.Lock()
	defer tl.mu.Unlock()

	bucket, exists := tl.buckets[tenantID]
	if !exists {
		bucket = &tokenBucket{
			capacity:   tl.defaultCapacity,
			tokens:     tl.defaultCapacity,
			refillRate: tl.defaultRefill,
			lastUpdate: time.Now(),
		}
		tl.buckets[tenantID] = bucket
	}

	return bucket.consume(1.0)
}
