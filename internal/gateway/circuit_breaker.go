package gateway

import (
	"sync"
	"time"

	"github.com/Yprnv7/go-multi-model-ai-gateway/internal/models"
)

// CircuitBreaker manages the failover state of an individual LLM provider.
type CircuitBreaker struct {
	mu              sync.RWMutex
	state           models.CircuitState
	failureThreshold int
	consecutiveFails int
	coolDownDuration time.Duration
	lastFailureTime time.Time
}

// NewCircuitBreaker constructs a new breaker with custom failure and cool-down thresholds.
func NewCircuitBreaker(failureThreshold int, coolDownDuration time.Duration) *CircuitBreaker {
	return &CircuitBreaker{
		state:            models.StateClosed,
		failureThreshold: failureThreshold,
		coolDownDuration: coolDownDuration,
	}
}

// AllowRequest returns true if the circuit allows an outbound request.
func (cb *CircuitBreaker) AllowRequest() bool {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	now := time.Now()

	switch cb.state {
	case models.StateClosed:
		return true
	case models.StateOpen:
		if now.Sub(cb.lastFailureTime) >= cb.coolDownDuration {
			cb.state = models.StateHalfOpen
			return true
		}
		return false
	case models.StateHalfOpen:
		// In half-open, allow a probe attempt
		return true
	default:
		return true
	}
}

// RecordSuccess transitions HALF_OPEN back to CLOSED and clears failure counters.
func (cb *CircuitBreaker) RecordSuccess() {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	cb.consecutiveFails = 0
	cb.state = models.StateClosed
}

// RecordFailure increments consecutive failures and trips breaker if threshold breached.
func (cb *CircuitBreaker) RecordFailure() {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	cb.consecutiveFails++
	cb.lastFailureTime = time.Now()

	if cb.consecutiveFails >= cb.failureThreshold || cb.state == models.StateHalfOpen {
		cb.state = models.StateOpen
	}
}

// GetState returns the current circuit state thread-safely.
func (cb *CircuitBreaker) GetState() models.CircuitState {
	cb.mu.RLock()
	defer cb.mu.RUnlock()

	if cb.state == models.StateOpen && time.Since(cb.lastFailureTime) >= cb.coolDownDuration {
		return models.StateHalfOpen
	}
	return cb.state
}
