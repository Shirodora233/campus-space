# =============================================================================
# Multi-stage Dockerfile for CampusSpace Go Microservices
# Build image (~850MB) -> Runtime Alpine image (~18MB, >97% size reduction)
# =============================================================================
FROM golang:1.23-alpine AS builder

ARG SERVICE=core-svc
ARG GOPROXY=https://goproxy.cn,direct
ENV GOPROXY=${GOPROXY}
ENV CGO_ENABLED=0
ENV GOOS=linux
ENV GOARCH=amd64

WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download

COPY . .
RUN go mod tidy && \
    go build -trimpath -ldflags="-s -w" -o /out/app ./cmd/${SERVICE}

# Minimal production runtime stage
FROM alpine:3.20 AS runtime
RUN apk add --no-cache ca-certificates tzdata && \
    adduser -D -u 10001 appuser
ENV TZ=Asia/Shanghai

WORKDIR /app
COPY --from=builder /out/app /app/app
USER appuser

EXPOSE 8001 8002 8003
ENTRYPOINT ["/app/app"]
