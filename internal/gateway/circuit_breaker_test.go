package gateway

import (
	"sync"
	"testing"
	"time"

	"github.com/Yprnv7/go-multi-model-ai-gateway/internal/models"
)

func TestCircuitBreaker_StateTransitions(t *testing.T) {
	cb := NewCircuitBreaker(3, 50*time.Millisecond)

	// 1. Initial state should be CLOSED
	if state := cb.GetState(); state != models.StateClosed {
		t.Fatalf("expected initial state CLOSED, got %v", state)
	}
	if !cb.AllowRequest() {
		t.Fatalf("expected request allowed in CLOSED state")
	}

	// 2. First 2 failures - still CLOSED
	cb.RecordFailure()
	cb.RecordFailure()
	if state := cb.GetState(); state != models.StateClosed {
		t.Fatalf("expected state CLOSED after 2 failures, got %v", state)
	}

	// 3. 3rd failure trips the breaker to OPEN
	cb.RecordFailure()
	if state := cb.GetState(); state != models.StateOpen {
		t.Fatalf("expected state OPEN after 3 failures, got %v", state)
	}
	if cb.AllowRequest() {
		t.Fatalf("expected request rejected in OPEN state before cool-down")
	}

	// 4. Cool-down elapses -> HALF_OPEN
	time.Sleep(60 * time.Millisecond)
	if state := cb.GetState(); state != models.StateHalfOpen {
		t.Fatalf("expected state HALF_OPEN after cool-down, got %v", state)
	}
	if !cb.AllowRequest() {
		t.Fatalf("expected request allowed in HALF_OPEN probe")
	}

	// 5. Successful probe transitions back to CLOSED
	cb.RecordSuccess()
	if state := cb.GetState(); state != models.StateClosed {
		t.Fatalf("expected state CLOSED after success in HALF_OPEN, got %v", state)
	}

	// 6. Test HALF_OPEN failure immediately trips back to OPEN
	cb.RecordFailure()
	cb.RecordFailure()
	cb.RecordFailure() // trip to OPEN
	time.Sleep(60 * time.Millisecond)
	if !cb.AllowRequest() { // transitions to HALF_OPEN
		t.Fatalf("expected request allowed in HALF_OPEN probe")
	}
	cb.RecordFailure() // fail probe
	if state := cb.GetState(); state != models.StateOpen {
		t.Fatalf("expected immediate transition to OPEN on failed probe, got %v", state)
	}
}

func TestCircuitBreaker_Concurrency(t *testing.T) {
	cb := NewCircuitBreaker(10, 100*time.Millisecond)
	var wg sync.WaitGroup

	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if idx%2 == 0 {
				cb.RecordFailure()
			} else {
				cb.RecordSuccess()
			}
			_ = cb.AllowRequest()
			_ = cb.GetState()
		}(i)
	}

	wg.Wait()
}
