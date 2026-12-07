# Build Stage
FROM golang:1.24-alpine AS builder

WORKDIR /app

# # Copy go module files
# COPY go.mod go.sum ./
# RUN go get github.com/eclipse/paho.mqtt.golang

# Copy source code
COPY . .

RUN go mod tidy

# Build static binary
RUN CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -o server main.go

# Production Stage
FROM alpine:latest

RUN apk --no-cache add ca-certificates tzdata

WORKDIR /app

# Copy binary from builder
COPY --from=builder /app/server /app/server
COPY --from=builder /app/store /app/store

EXPOSE 8080

CMD ["/app/server", "-port", "8080", "-db", "data.json", "-mqtt", "mqtt:1883"]
