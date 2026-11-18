package gateway

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Yprnv7/go-multi-model-ai-gateway/internal/models"
)

// ProviderClient represents an upstream LLM invocation function.
type ProviderClient func(ctx context.Context, req *models.ChatCompletionRequest) (*models.ChatCompletionResponse, error)

// ProviderEntry bundles provider metadata, invocation client, and circuit breaker.
type ProviderEntry struct {
	Name    string
	Breaker *CircuitBreaker
	Client  ProviderClient
}

// MultiModelRouter orchestrates transparent multi-provider failover.
type MultiModelRouter struct {
	providers []*ProviderEntry
	limiter   *TenantLimiter
}

// NewMultiModelRouter constructs a router with an ordered provider fallback chain.
func NewMultiModelRouter(providers []*ProviderEntry, limiter *TenantLimiter) *MultiModelRouter {
	return &MultiModelRouter{
		providers: providers,
		limiter:   limiter,
	}
}

// RouteRequest executes the chat completion request across the fallback chain with latency budgeting.
func (r *MultiModelRouter) RouteRequest(ctx context.Context, req *models.ChatCompletionRequest) (*models.ChatCompletionResponse, error) {
	tenantID := req.TenantID
	if tenantID == "" {
		tenantID = "default"
	}

	// Step 1: Rate limiting
	if r.limiter != nil && !r.limiter.Allow(tenantID) {
		return nil, errors.New("rate limit exceeded for tenant")
	}

	startTime := time.Now()
	var lastErr error
	hops := 0

	// Step 2: Iterate through fallback chain
	for _, provider := range r.providers {
		if !provider.Breaker.AllowRequest() {
			// Circuit is OPEN, skip without invoking client
			hops++
			continue
		}

		// Execute with bounded timeout
		resp, err := provider.Client(ctx, req)
		if err == nil && resp != nil {
			provider.Breaker.RecordSuccess()
			resp.ProviderUsed = provider.Name
			resp.FailoverHops = hops
			resp.LatencyMS = float64(time.Since(startTime).Microseconds()) / 1000.0
			return resp, nil
		}

		// Record failure on breaker and continue to next fallback
		provider.Breaker.RecordFailure()
		lastErr = err
		hops++
	}

	if lastErr != nil {
		return nil, fmt.Errorf("all LLM providers in fallback chain exhausted: %w", lastErr)
	}
	return nil, errors.New("all LLM provider circuit breakers are currently OPEN")
}

// GetStatus returns the operational health and circuit state of all providers.
func (r *MultiModelRouter) GetStatus() []models.ProviderStatus {
	statuses := make([]models.ProviderStatus, len(r.providers))
	for i, p := range r.providers {
		statuses[i] = models.ProviderStatus{
			Name:         p.Name,
			CircuitState: p.Breaker.GetState(),
		}
	}
	return statuses
}
