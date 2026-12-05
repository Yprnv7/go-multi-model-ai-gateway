FROM golang:1.23-alpine@sha256:383395b794dffa5b53012a212365d40c8e37109a626ca30d6151c8348d380b5f AS builder

WORKDIR /app
COPY go.mod ./
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /gateway cmd/server/main.go

FROM alpine:latest@sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc
RUN apk --no-cache add ca-certificates && \
    addgroup -S appuser && adduser -S appuser -G appuser
WORKDIR /app
COPY --from=builder /gateway ./gateway
RUN chown -R appuser:appuser /app
USER appuser
EXPOSE 8080
CMD ["./gateway"]
