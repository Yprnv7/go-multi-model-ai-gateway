package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Yprnv7/go-multi-model-ai-gateway/internal/gateway"
	"github.com/Yprnv7/go-multi-model-ai-gateway/internal/models"
)

func setupTestServer() (*Server, *gateway.MultiModelRouter) {
	cbGemini := gateway.NewCircuitBreaker(3, 1*time.Second)
	clientGemini := func(ctx context.Context, req *models.ChatCompletionRequest) (*models.ChatCompletionResponse, error) {
		if req.Model == "force-error" {
			return nil, errors.New("simulated gemini 500 error")
		}
		return &models.ChatCompletionResponse{
			ID:    "chatcmpl-test-123",
			Model: "gemini-1.5-pro",
			Choices: []models.ChatChoice{
				{
					Index:        0,
					Message:      models.ChatMessage{Role: "assistant", Content: "Simulated completion response"},
					FinishReason: "stop",
				},
			},
		}, nil
	}

	cbClaude := gateway.NewCircuitBreaker(3, 1*time.Second)
	clientClaude := func(ctx context.Context, req *models.ChatCompletionRequest) (*models.ChatCompletionResponse, error) {
		return &models.ChatCompletionResponse{
			ID:    "chatcmpl-claude-456",
			Model: "claude-3-5-sonnet",
			Choices: []models.ChatChoice{
				{
					Index:        0,
					Message:      models.ChatMessage{Role: "assistant", Content: "Fallback completion from Claude"},
					FinishReason: "stop",
				},
			},
		}, nil
	}

	limiter := gateway.NewTenantLimiter(10, 10)
	router := gateway.NewMultiModelRouter([]*gateway.ProviderEntry{
		{Name: "gemini", Breaker: cbGemini, Client: clientGemini},
		{Name: "claude", Breaker: cbClaude, Client: clientClaude},
	}, limiter)

	server := NewServer(router)
	return server, router
}

func TestServer_HealthEndpoint(t *testing.T) {
	server, _ := setupTestServer()
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rr := httptest.NewRecorder()

	server.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rr.Code)
	}

	var resp map[string]string
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode json: %v", err)
	}
	if resp["status"] != "healthy" {
		t.Fatalf("expected status healthy, got %s", resp["status"])
	}

	// Method not allowed
	reqPost := httptest.NewRequest(http.MethodPost, "/health", nil)
	rrPost := httptest.NewRecorder()
	server.ServeHTTP(rrPost, reqPost)
	if rrPost.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 Method Not Allowed, got %d", rrPost.Code)
	}
}

func TestServer_GatewayStatusEndpoint(t *testing.T) {
	server, _ := setupTestServer()
	req := httptest.NewRequest(http.MethodGet, "/v1/gateway/status", nil)
	rr := httptest.NewRecorder()

	server.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rr.Code)
	}

	var statuses []models.ProviderStatus
	if err := json.Unmarshal(rr.Body.Bytes(), &statuses); err != nil {
		t.Fatalf("failed to decode json: %v", err)
	}
	if len(statuses) != 2 {
		t.Fatalf("expected 2 providers in status, got %d", len(statuses))
	}

	// Method not allowed
	reqPost := httptest.NewRequest(http.MethodPost, "/v1/gateway/status", nil)
	rrPost := httptest.NewRecorder()
	server.ServeHTTP(rrPost, reqPost)
	if rrPost.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 Method Not Allowed, got %d", rrPost.Code)
	}
}

func TestServer_ChatCompletions_Success(t *testing.T) {
	server, _ := setupTestServer()

	payload := models.ChatCompletionRequest{
		Model: "gemini-1.5-pro",
		Messages: []models.ChatMessage{
			{Role: "user", Content: "Calculate optimal data partitions"},
		},
		Stream: false,
	}
	body, _ := json.Marshal(payload)

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
	rr := httptest.NewRecorder()

	server.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d, body: %s", rr.Code, rr.Body.String())
	}

	var resp models.ChatCompletionResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.ProviderUsed != "gemini" {
		t.Fatalf("expected provider gemini, got %s", resp.ProviderUsed)
	}
	if len(resp.Choices) == 0 || resp.Choices[0].Message.Content != "Simulated completion response" {
		t.Fatalf("unexpected choice response: %+v", resp.Choices)
	}
}

func TestServer_ChatCompletions_StreamingSSE(t *testing.T) {
	server, _ := setupTestServer()

	payload := models.ChatCompletionRequest{
		Model: "gemini-1.5-pro",
		Messages: []models.ChatMessage{
			{Role: "user", Content: "Stream this response"},
		},
		Stream: true,
	}
	body, _ := json.Marshal(payload)

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
	rr := httptest.NewRecorder()

	server.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rr.Code)
	}

	contentType := rr.Header().Get("Content-Type")
	if !strings.Contains(contentType, "text/event-stream") {
		t.Fatalf("expected Content-Type text/event-stream, got %s", contentType)
	}

	bodyStr := rr.Body.String()
	if !strings.Contains(bodyStr, "data:") || !strings.Contains(bodyStr, "[DONE]") {
		t.Fatalf("expected SSE stream chunks and [DONE], got:\n%s", bodyStr)
	}
}

func TestServer_ChatCompletions_InvalidRequests(t *testing.T) {
	server, _ := setupTestServer()

	// 1. Invalid JSON
	reqBadJSON := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader("{invalid-json"))
	rrBadJSON := httptest.NewRecorder()
	server.ServeHTTP(rrBadJSON, reqBadJSON)
	if rrBadJSON.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request on invalid JSON, got %d", rrBadJSON.Code)
	}

	// 2. Empty messages
	emptyMessagesPayload := `{"model": "test", "messages": []}`
	reqEmpty := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(emptyMessagesPayload))
	rrEmpty := httptest.NewRecorder()
	server.ServeHTTP(rrEmpty, reqEmpty)
	if rrEmpty.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request on empty messages, got %d", rrEmpty.Code)
	}

	// 3. Method not allowed
	reqGet := httptest.NewRequest(http.MethodGet, "/v1/chat/completions", nil)
	rrGet := httptest.NewRecorder()
	server.ServeHTTP(rrGet, reqGet)
	if rrGet.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 Method Not Allowed on GET, got %d", rrGet.Code)
	}
}

func TestServer_ChatCompletions_FailoverToClaude(t *testing.T) {
	server, _ := setupTestServer()

	// "force-error" causes Gemini to return an error, triggering automatic failover to Claude
	payload := models.ChatCompletionRequest{
		Model: "force-error",
		Messages: []models.ChatMessage{
			{Role: "user", Content: "Force failover"},
		},
	}
	body, _ := json.Marshal(payload)

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
	rr := httptest.NewRecorder()

	server.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 OK after failover, got %d", rr.Code)
	}

	var resp models.ChatCompletionResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.ProviderUsed != "claude" {
		t.Fatalf("expected provider claude after failover, got %s", resp.ProviderUsed)
	}
	if resp.FailoverHops != 1 {
		t.Fatalf("expected 1 failover hop, got %d", resp.FailoverHops)
	}
}

func TestServer_ChatCompletions_RateLimitAndAllDown(t *testing.T) {
	cb1 := gateway.NewCircuitBreaker(1, 1*time.Second)
	client1 := func(ctx context.Context, req *models.ChatCompletionRequest) (*models.ChatCompletionResponse, error) {
		return nil, errors.New("upstream dead")
	}
	limiter := gateway.NewTenantLimiter(0, 0) // zero tokens immediately
	router := gateway.NewMultiModelRouter([]*gateway.ProviderEntry{
		{Name: "p1", Breaker: cb1, Client: client1},
	}, limiter)
	server := NewServer(router)

	// Rate limit test (429)
	reqRate := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"m","messages":[{"role":"user","content":"hi"}]}`))
	rrRate := httptest.NewRecorder()
	server.ServeHTTP(rrRate, reqRate)
	if rrRate.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 Too Many Requests, got %d", rrRate.Code)
	}

	// All down test without rate limit (502)
	routerNoLimit := gateway.NewMultiModelRouter([]*gateway.ProviderEntry{
		{Name: "p1", Breaker: cb1, Client: client1},
	}, nil)
	serverNoLimit := NewServer(routerNoLimit)
	reqDown := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"m","messages":[{"role":"user","content":"hi"}]}`))
	rrDown := httptest.NewRecorder()
	serverNoLimit.ServeHTTP(rrDown, reqDown)
	if rrDown.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 Bad Gateway, got %d", rrDown.Code)
	}
}

