package models

import "time"

// CircuitState represents the state of a provider circuit breaker.
type CircuitState string

const (
	StateClosed   CircuitState = "CLOSED"
	StateOpen     CircuitState = "OPEN"
	StateHalfOpen CircuitState = "HALF_OPEN"
)

// ChatMessage represents a single message turn in the conversation.
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ChatCompletionRequest is the OpenAI-compatible incoming request payload.
type ChatCompletionRequest struct {
	Model       string        `json:"model"`
	Messages    []ChatMessage `json:"messages"`
	Stream      bool          `json:"stream"`
	Temperature float64       `json:"temperature"`
	TenantID    string        `json:"tenant_id,omitempty"`
}

// ChatChoice represents an individual completion choice.
type ChatChoice struct {
	Index        int         `json:"index"`
	Message      ChatMessage `json:"message"`
	FinishReason string      `json:"finish_reason"`
}

// ChatCompletionResponse is the final response returned to the caller.
type ChatCompletionResponse struct {
	ID           string       `json:"id"`
	Model        string       `json:"model"`
	Choices      []ChatChoice `json:"choices"`
	ProviderUsed string       `json:"provider_used"`
	LatencyMS    float64      `json:"latency_ms"`
	FailoverHops int          `json:"failover_hops"`
}

// ProviderStatus tracks the live operational health and circuit state of an upstream LLM.
type ProviderStatus struct {
	Name             string       `json:"name"`
	CircuitState     CircuitState `json:"circuit_state"`
	FailureCount     int          `json:"failure_count"`
	SuccessCount     int          `json:"success_count"`
	LastFailureTime  time.Time    `json:"last_failure_time"`
	AverageLatencyMS float64      `json:"average_latency_ms"`
}
