package gateway

import (
	"sync"
	"testing"
	"time"
)

func TestTenantLimiter_TokenConsumptionAndRefill(t *testing.T) {
	// Capacity 2, refill 10 per second
	limiter := NewTenantLimiter(2, 10)

	// Consume 2 tokens
	if !limiter.Allow("tenant-a") {
		t.Fatalf("expected token 1 to be allowed")
	}
	if !limiter.Allow("tenant-a") {
		t.Fatalf("expected token 2 to be allowed")
	}

	// 3rd token immediate call should fail (capacity exhausted)
	if limiter.Allow("tenant-a") {
		t.Fatalf("expected 3rd token to be rejected immediately")
	}

	// Wait 120ms for refill (~1.2 tokens)
	time.Sleep(120 * time.Millisecond)

	if !limiter.Allow("tenant-a") {
		t.Fatalf("expected refilled token to be allowed")
	}
}

func TestTenantLimiter_MultiTenantIsolation(t *testing.T) {
	limiter := NewTenantLimiter(1, 1)

	// Exhaust tenant-a
	if !limiter.Allow("tenant-a") {
		t.Fatalf("expected tenant-a first call allowed")
	}
	if limiter.Allow("tenant-a") {
		t.Fatalf("expected tenant-a second call blocked")
	}

	// tenant-b should NOT be blocked by tenant-a's exhaustion
	if !limiter.Allow("tenant-b") {
		t.Fatalf("expected tenant-b first call allowed despite tenant-a exhaustion")
	}
}

func TestTenantLimiter_Concurrency(t *testing.T) {
	limiter := NewTenantLimiter(100, 50)
	var wg sync.WaitGroup

	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			tenant := "tenant-common"
			if id%2 == 0 {
				tenant = "tenant-alt"
			}
			_ = limiter.Allow(tenant)
		}(i)
	}

	wg.Wait()
}
