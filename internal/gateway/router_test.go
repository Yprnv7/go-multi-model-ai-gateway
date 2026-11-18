package gateway

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Yprnv7/go-multi-model-ai-gateway/internal/models"
)

func TestMultiModelRouter_PrimarySuccess(t *testing.T) {
	cb1 := NewCircuitBreaker(3, 1*time.Second)
	client1 := func(ctx context.Context, req *models.ChatCompletionRequest) (*models.ChatCompletionResponse, error) {
		return &models.ChatCompletionResponse{
			ID:    "resp-gemini",
			Model: "gemini-1.5-pro",
			Choices: []models.ChatChoice{
				{Index: 0, Message: models.ChatMessage{Role: "assistant", Content: "Hello from Gemini"}},
			},
		}, nil
	}

	router := NewMultiModelRouter([]*ProviderEntry{
		{Name: "gemini", Breaker: cb1, Client: client1},
	}, nil)

	req := &models.ChatCompletionRequest{
		Model:    "auto",
		Messages: []models.ChatMessage{{Role: "user", Content: "Hi"}},
	}

	resp, err := router.RouteRequest(context.Background(), req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.ProviderUsed != "gemini" {
		t.Fatalf("expected provider gemini, got %s", resp.ProviderUsed)
	}
	if resp.FailoverHops != 0 {
		t.Fatalf("expected 0 failover hops, got %d", resp.FailoverHops)
	}
}

func TestMultiModelRouter_FailoverCascade(t *testing.T) {
	cbGemini := NewCircuitBreaker(1, 1*time.Second)
	clientGemini := func(ctx context.Context, req *models.ChatCompletionRequest) (*models.ChatCompletionResponse, error) {
		return nil, errors.New("gemini 503 service unavailable")
	}

	cbClaude := NewCircuitBreaker(3, 1*time.Second)
	clientClaude := func(ctx context.Context, req *models.ChatCompletionRequest) (*models.ChatCompletionResponse, error) {
		return &models.ChatCompletionResponse{
			ID:    "resp-claude",
			Model: "claude-3-5-sonnet",
			Choices: []models.ChatChoice{
				{Index: 0, Message: models.ChatMessage{Role: "assistant", Content: "Failover response from Claude"}},
			},
		}, nil
	}

	router := NewMultiModelRouter([]*ProviderEntry{
		{Name: "gemini", Breaker: cbGemini, Client: clientGemini},
		{Name: "claude", Breaker: cbClaude, Client: clientClaude},
	}, nil)

	req := &models.ChatCompletionRequest{
		Model:    "auto",
		Messages: []models.ChatMessage{{Role: "user", Content: "Hi"}},
	}

	resp, err := router.RouteRequest(context.Background(), req)
	if err != nil {
		t.Fatalf("unexpected error during failover: %v", err)
	}
	if resp.ProviderUsed != "claude" {
		t.Fatalf("expected failover to claude, got %s", resp.ProviderUsed)
	}
	if resp.FailoverHops != 1 {
		t.Fatalf("expected 1 failover hop, got %d", resp.FailoverHops)
	}
	if cbGemini.GetState() != models.StateOpen {
		t.Fatalf("expected gemini breaker to be OPEN after failure threshold reached")
	}

	// Next call should skip Gemini entirely due to OPEN circuit
	resp2, err := router.RouteRequest(context.Background(), req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp2.ProviderUsed != "claude" {
		t.Fatalf("expected routed to claude, got %s", resp2.ProviderUsed)
	}
}

func TestMultiModelRouter_AllExhausted(t *testing.T) {
	cb1 := NewCircuitBreaker(3, 1*time.Second)
	client1 := func(ctx context.Context, req *models.ChatCompletionRequest) (*models.ChatCompletionResponse, error) {
		return nil, errors.New("provider 1 timeout")
	}

	cb2 := NewCircuitBreaker(3, 1*time.Second)
	client2 := func(ctx context.Context, req *models.ChatCompletionRequest) (*models.ChatCompletionResponse, error) {
		return nil, errors.New("provider 2 quota exceeded")
	}

	router := NewMultiModelRouter([]*ProviderEntry{
		{Name: "p1", Breaker: cb1, Client: client1},
		{Name: "p2", Breaker: cb2, Client: client2},
	}, nil)

	req := &models.ChatCompletionRequest{
		Model:    "auto",
		Messages: []models.ChatMessage{{Role: "user", Content: "Hi"}},
	}

	_, err := router.RouteRequest(context.Background(), req)
	if err == nil {
		t.Fatalf("expected error when all providers fail, got nil")
	}
}

func TestMultiModelRouter_RateLimiterRejection(t *testing.T) {
	limiter := NewTenantLimiter(0, 0) // zero tokens immediately
	cb := NewCircuitBreaker(3, 1*time.Second)
	client := func(ctx context.Context, req *models.ChatCompletionRequest) (*models.ChatCompletionResponse, error) {
		return &models.ChatCompletionResponse{}, nil
	}

	router := NewMultiModelRouter([]*ProviderEntry{
		{Name: "p1", Breaker: cb, Client: client},
	}, limiter)

	req := &models.ChatCompletionRequest{
		TenantID: "tenant-blocked",
		Messages: []models.ChatMessage{{Role: "user", Content: "Hi"}},
	}

	_, err := router.RouteRequest(context.Background(), req)
	if err == nil || err.Error() != "rate limit exceeded for tenant" {
		t.Fatalf("expected rate limit error, got %v", err)
	}
}

func TestMultiModelRouter_GetStatus(t *testing.T) {
	cb1 := NewCircuitBreaker(3, 1*time.Second)
	router := NewMultiModelRouter([]*ProviderEntry{
		{Name: "gemini", Breaker: cb1, Client: nil},
	}, nil)

	status := router.GetStatus()
	if len(status) != 1 || status[0].Name != "gemini" || status[0].CircuitState != models.StateClosed {
		t.Fatalf("unexpected status output: %+v", status)
	}
}
