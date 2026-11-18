package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Yprnv7/go-multi-model-ai-gateway/internal/api"
	"github.com/Yprnv7/go-multi-model-ai-gateway/internal/gateway"
	"github.com/Yprnv7/go-multi-model-ai-gateway/internal/models"
)

func createSimulatedProvider(name, modelName string) gateway.ProviderClient {
	return func(ctx context.Context, req *models.ChatCompletionRequest) (*models.ChatCompletionResponse, error) {
		// Simulates realistic upstream LLM invocation
		return &models.ChatCompletionResponse{
			ID:    fmt.Sprintf("chatcmpl-%s-%d", name, time.Now().UnixNano()),
			Model: modelName,
			Choices: []models.ChatChoice{
				{
					Index: 0,
					Message: models.ChatMessage{
						Role:    "assistant",
						Content: fmt.Sprintf("[%s:%s] Processed query successfully.", name, modelName),
					},
					FinishReason: "stop",
				},
			},
		}, nil
	}
}

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	// Configure providers with 3-failure trip threshold and 30s cool-down
	geminiBreaker := gateway.NewCircuitBreaker(3, 30*time.Second)
	claudeBreaker := gateway.NewCircuitBreaker(3, 30*time.Second)
	openaiBreaker := gateway.NewCircuitBreaker(3, 30*time.Second)

	providers := []*gateway.ProviderEntry{
		{Name: "gemini", Breaker: geminiBreaker, Client: createSimulatedProvider("gemini", "gemini-1.5-pro")},
		{Name: "claude", Breaker: claudeBreaker, Client: createSimulatedProvider("claude", "claude-3-5-sonnet")},
		{Name: "openai", Breaker: openaiBreaker, Client: createSimulatedProvider("openai", "gpt-4o")},
	}

	// Multi-tenant limiter: default 100 capacity, 50 tokens/sec refill
	limiter := gateway.NewTenantLimiter(100.0, 50.0)

	router := gateway.NewMultiModelRouter(providers, limiter)
	server := api.NewServer(router)

	httpServer := &http.Server{
		Addr:         ":" + port,
		Handler:      server,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	go func() {
		log.Printf("🚀 go-multi-model-ai-gateway listening on http://0.0.0.0:%s", port)
		log.Printf("⚡ Endpoints: /health | /v1/gateway/status | /v1/chat/completions")
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Server startup failure: %v", err)
		}
	}()

	<-stop
	log.Println("Shutting down gateway gracefully...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		log.Printf("Graceful shutdown error: %v", err)
	}
	log.Println("Gateway stopped.")
}
