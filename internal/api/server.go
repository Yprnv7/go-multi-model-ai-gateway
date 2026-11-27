package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/Yprnv7/go-multi-model-ai-gateway/internal/gateway"
	"github.com/Yprnv7/go-multi-model-ai-gateway/internal/models"
)

// Server encapsulates the HTTP gateway routing and middleware.
type Server struct {
	router *gateway.MultiModelRouter
	mux    *http.ServeMux
}

// NewServer initializes the HTTP handler routes.
func NewServer(router *gateway.MultiModelRouter) *Server {
	s := &Server{
		router: router,
		mux:    http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) routes() {
	s.mux.HandleFunc("/health", s.handleHealth)
	s.mux.HandleFunc("/v1/gateway/status", s.handleStatus)
	s.mux.HandleFunc("/v1/chat/completions", s.handleCompletions)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"status":  "healthy",
		"service": "go-multi-model-ai-gateway",
	})
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(s.router.GetStatus())
}

func (s *Server) handleCompletions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req models.ChatCompletionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		log.Printf("[ERROR] Invalid JSON body: %v", err)
		http.Error(w, "Invalid JSON body", http.StatusBadRequest)
		return
	}

	if len(req.Messages) == 0 {
		http.Error(w, "Messages array cannot be empty", http.StatusBadRequest)
		return
	}

	ctx, cancel := contextWithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	resp, err := s.router.RouteRequest(ctx, &req)
	if err != nil {
		if err.Error() == "rate limit exceeded for tenant" {
			http.Error(w, err.Error(), http.StatusTooManyRequests)
			return
		}
		log.Printf("[ERROR] Gateway routing failure: %v", err)
		http.Error(w, "Gateway routing failure", http.StatusBadGateway)
		return
	}

	// Handle SSE streaming if requested
	if req.Stream {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")

		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "Streaming unsupported", http.StatusInternalServerError)
			return
		}

		// Stream content chunks
		content := ""
		if len(resp.Choices) > 0 {
			content = resp.Choices[0].Message.Content
		}

		chunkJSON, _ := json.Marshal(map[string]any{
			"id":     resp.ID,
			"model":  resp.Model,
			"choice": map[string]string{"delta": content},
		})
		_, _ = fmt.Fprintf(w, "data: %s\n\n", chunkJSON)
		_, _ = fmt.Fprintf(w, "data: [DONE]\n\n")
		flusher.Flush()
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(resp)
}

func contextWithTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, d)
}
