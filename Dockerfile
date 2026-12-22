# Multi-stage build: compile in a full Go image, run in a slim runtime image.
FROM golang:1.27-alpine AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /uptime-monitor ./cmd/uptime-monitor

FROM alpine:3.20

RUN apk add --no-cache ca-certificates wget
WORKDIR /app
COPY --from=builder /uptime-monitor /app/uptime-monitor
COPY --from=builder /src/migrations /app/migrations

EXPOSE 8080
ENTRYPOINT ["/app/uptime-monitor"]
