@echo off
echo Creating Dockerfile for each service...

echo Creating Dockerfile.image-processor...
(
echo FROM golang:1.21-alpine AS builder
echo.
echo WORKDIR /app
echo.
echo RUN apk add --no-cache git ca-certificates tzdata
echo.
echo COPY go.mod go.sum ./
echo RUN go mod download
echo.
echo COPY . .
echo.
echo RUN CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -o main ./cmd/image-processor
echo.
echo FROM alpine:latest
echo.
echo RUN apk --no-cache add ca-certificates tzdata
echo.
echo WORKDIR /app
echo.
echo COPY --from=builder /app/main .
echo.
echo RUN mkdir -p ./temp
echo.
echo EXPOSE 8002
echo.
echo CMD ["./main"]
) > Dockerfile.image-processor

echo Creating Dockerfile.video-generator...
(
echo FROM golang:1.21-alpine AS builder
echo.
echo WORKDIR /app
echo.
echo RUN apk add --no-cache git ca-certificates tzdata
echo.
echo COPY go.mod go.sum ./
echo RUN go mod download
echo.
echo COPY . .
echo.
echo RUN CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -o main ./cmd/video-generator
echo.
echo FROM alpine:latest
echo.
echo RUN apk --no-cache add ca-certificates tzdata
echo.
echo WORKDIR /app
echo.
echo COPY --from=builder /app/main .
echo.
echo RUN mkdir -p ./temp
echo.
echo EXPOSE 8003
echo.
echo CMD ["./main"]
) > Dockerfile.video-generator

echo Creating Dockerfile.subtitle-processor...
(
echo FROM golang:1.21-alpine AS builder
echo.
echo WORKDIR /app
echo.
echo RUN apk add --no-cache git ca-certificates tzdata
echo.
echo COPY go.mod go.sum ./
echo RUN go mod download
echo.
echo COPY . .
echo.
echo RUN CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -o main ./cmd/subtitle-processor
echo.
echo FROM alpine:latest
echo.
echo RUN apk --no-cache add ca-certificates tzdata
echo.
echo WORKDIR /app
echo.
echo COPY --from=builder /app/main .
echo.
echo RUN mkdir -p ./temp
echo.
echo EXPOSE 8004
echo.
echo CMD ["./main"]
) > Dockerfile.subtitle-processor

echo Creating Dockerfile.file-manager...
(
echo FROM golang:1.21-alpine AS builder
echo.
echo WORKDIR /app
echo.
echo RUN apk add --no-cache git ca-certificates tzdata
echo.
echo COPY go.mod go.sum ./
echo RUN go mod download
echo.
echo COPY . .
echo.
echo RUN CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -o main ./cmd/file-manager
echo.
echo FROM alpine:latest
echo.
echo RUN apk --no-cache add ca-certificates tzdata
echo.
echo WORKDIR /app
echo.
echo COPY --from=builder /app/main .
echo.
echo RUN mkdir -p ./temp
echo.
echo EXPOSE 8005
echo.
echo CMD ["./main"]
) > Dockerfile.file-manager

echo Creating Dockerfile.external-api-proxy...
(
echo FROM golang:1.21-alpine AS builder
echo.
echo WORKDIR /app
echo.
echo RUN apk add --no-cache git ca-certificates tzdata
echo.
echo COPY go.mod go.sum ./
echo RUN go mod download
echo.
echo COPY . .
echo.
echo RUN CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -o main ./cmd/external-api-proxy
echo.
echo FROM alpine:latest
echo.
echo RUN apk --no-cache add ca-certificates tzdata
echo.
echo WORKDIR /app
echo.
echo COPY --from=builder /app/main .
echo.
echo EXPOSE 8006
echo.
echo CMD ["./main"]
) > Dockerfile.external-api-proxy

echo Creating Dockerfile.notification-service...
(
echo FROM golang:1.21-alpine AS builder
echo.
echo WORKDIR /app
echo.
echo RUN apk add --no-cache git ca-certificates tzdata
echo.
echo COPY go.mod go.sum ./
echo RUN go mod download
echo.
echo COPY . .
echo.
echo RUN CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -o main ./cmd/notification-service
echo.
echo FROM alpine:latest
echo.
echo RUN apk --no-cache add ca-certificates tzdata
echo.
echo WORKDIR /app
echo.
echo COPY --from=builder /app/main .
echo.
echo EXPOSE 8007
echo.
echo CMD ["./main"]
) > Dockerfile.notification-service

echo All Dockerfiles created successfully!
pause