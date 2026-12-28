package gateway

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Yprnv7/go-multi-model-ai-gateway/internal/models"
)

func FuzzMultiModelRouter(f *testing.F) {
	f.Add("tenant-a", "hello", true, false)
	f.Add("", "", false, true)
	f.Add("a/b/c\x00", "prompt with special chars <>\"'", false, false)

	f.Fuzz(func(t *testing.T, tenantID, prompt string, failPrimary, failSecondary bool) {
		b1 := NewCircuitBreaker(2, 10*time.Millisecond)
		b2 := NewCircuitBreaker(2, 10*time.Millisecond)
		limiter := NewTenantLimiter(100, 100)

		router := NewMultiModelRouter([]*ProviderEntry{
			{
				Name:    "primary",
				Breaker: b1,
				Client: func(_ context.Context, req *models.ChatCompletionRequest) (*models.ChatCompletionResponse, error) {
					if failPrimary {
						return nil, errors.New("primary unavailable")
					}
					return &models.ChatCompletionResponse{
						Choices: []models.ChatChoice{
							{Index: 0, Message: models.ChatMessage{Role: "assistant", Content: req.Messages[0].Content}},
						},
					}, nil
				},
			},
			{
				Name:    "secondary",
				Breaker: b2,
				Client: func(_ context.Context, req *models.ChatCompletionRequest) (*models.ChatCompletionResponse, error) {
					if failSecondary {
						return nil, errors.New("secondary unavailable")
					}
					return &models.ChatCompletionResponse{
						Choices: []models.ChatChoice{
							{Index: 0, Message: models.ChatMessage{Role: "assistant", Content: req.Messages[0].Content}},
						},
					}, nil
				},
			},
		}, limiter)

		req := &models.ChatCompletionRequest{
			TenantID: tenantID,
			Messages: []models.ChatMessage{{Role: "user", Content: prompt}},
		}
		resp, err := router.RouteRequest(context.Background(), req)
		if !failPrimary && (err != nil || resp == nil || resp.ProviderUsed != "primary") {
			t.Fatalf("expected primary success, got resp=%v err=%v", resp, err)
		}
		if failPrimary && !failSecondary && (err != nil || resp == nil || resp.ProviderUsed != "secondary") {
			t.Fatalf("expected failover to secondary, got resp=%v err=%v", resp, err)
		}
		if failPrimary && failSecondary && err == nil {
			t.Fatalf("expected error when all providers fail")
		}
	})
}
