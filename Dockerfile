# 多階段構建 Dockerfile
# 這個 Dockerfile 可以通過 --target 參數構建不同的服務

# 基礎階段
FROM golang:1.21-alpine AS base
WORKDIR /app

# 安裝必要的工具
RUN apk add --no-cache git ca-certificates tzdata

# 複製 go mod 文件
COPY go.mod go.sum ./
RUN go mod download

# 複製源代碼
COPY . .

# API Gateway
FROM base AS api-gateway-builder
RUN CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -o main ./cmd/api-gateway

FROM alpine:latest AS api-gateway
RUN apk --no-cache add ca-certificates tzdata
WORKDIR /root/
COPY --from=api-gateway-builder /app/main .
COPY --from=api-gateway-builder /app/temp ./temp
EXPOSE 8000
CMD ["./main"]

# Task Manager
FROM base AS task-manager-builder
RUN CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -o main ./cmd/task-manager

FROM alpine:latest AS task-manager
RUN apk --no-cache add ca-certificates tzdata
WORKDIR /root/
COPY --from=task-manager-builder /app/main .
COPY --from=task-manager-builder /app/temp ./temp
EXPOSE 8001
CMD ["./main"]

# Image Processor
FROM base AS image-processor-builder
RUN CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -o main ./cmd/image-processor

FROM alpine:latest AS image-processor
RUN apk --no-cache add ca-certificates tzdata
WORKDIR /root/
COPY --from=image-processor-builder /app/main .
COPY --from=image-processor-builder /app/temp ./temp
EXPOSE 8002
CMD ["./main"]

# Video Generator
FROM base AS video-generator-builder
RUN CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -o main ./cmd/video-generator

FROM alpine:latest AS video-generator
RUN apk --no-cache add ca-certificates tzdata
WORKDIR /root/
COPY --from=video-generator-builder /app/main .
COPY --from=video-generator-builder /app/temp ./temp
EXPOSE 8003
CMD ["./main"]

# Subtitle Processor
FROM base AS subtitle-processor-builder
RUN CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -o main ./cmd/subtitle-processor

FROM alpine:latest AS subtitle-processor
RUN apk --no-cache add ca-certificates tzdata
WORKDIR /root/
COPY --from=subtitle-processor-builder /app/main .
COPY --from=subtitle-processor-builder /app/temp ./temp
EXPOSE 8004
CMD ["./main"]

# File Manager
FROM base AS file-manager-builder
RUN CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -o main ./cmd/file-manager

FROM alpine:latest AS file-manager
RUN apk --no-cache add ca-certificates tzdata
WORKDIR /root/
COPY --from=file-manager-builder /app/main .
COPY --from=file-manager-builder /app/temp ./temp
EXPOSE 8005
CMD ["./main"]

# External API Proxy
FROM base AS external-api-proxy-builder
RUN CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -o main ./cmd/external-api-proxy

FROM alpine:latest AS external-api-proxy
RUN apk --no-cache add ca-certificates tzdata
WORKDIR /root/
COPY --from=external-api-proxy-builder /app/main .
EXPOSE 8006
CMD ["./main"]

# Notification Service
FROM base AS notification-service-builder
RUN CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -o main ./cmd/notification-service

FROM alpine:latest AS notification-service
RUN apk --no-cache add ca-certificates tzdata
WORKDIR /root/
COPY --from=notification-service-builder /app/main .
EXPOSE 8007
CMD ["./main"]