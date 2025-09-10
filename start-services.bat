@echo off
echo Starting GenVideoSub_Go Microservices...
echo.

echo Creating temp directories...
mkdir temp\images 2>nul
mkdir temp\videos 2>nul
mkdir temp\subtitled 2>nul
mkdir temp\uploads 2>nul
mkdir temp\downloads 2>nul
mkdir temp\processed 2>nul

echo Installing Go dependencies...
go mod tidy

echo.
echo Starting services in background...
echo.

echo Starting Task Manager (Port 8001)...
start "Task Manager" cmd /c "go run ./cmd/task-manager/main.go"
timeout /t 2 /nobreak >nul

echo Starting Image Processor (Port 8002)...
start "Image Processor" cmd /c "go run ./cmd/image-processor/main.go"
timeout /t 2 /nobreak >nul

echo Starting Video Generator (Port 8003)...
start "Video Generator" cmd /c "go run ./cmd/video-generator/main.go"
timeout /t 2 /nobreak >nul

echo Starting Subtitle Processor (Port 8004)...
start "Subtitle Processor" cmd /c "go run ./cmd/subtitle-processor/main.go"
timeout /t 2 /nobreak >nul

echo Starting File Manager (Port 8005)...
start "File Manager" cmd /c "go run ./cmd/file-manager/main.go"
timeout /t 2 /nobreak >nul

echo Starting External API Proxy (Port 8006)...
start "External API Proxy" cmd /c "go run ./cmd/external-api-proxy/main.go"
timeout /t 2 /nobreak >nul

echo Starting Notification Service (Port 8007)...
start "Notification Service" cmd /c "go run ./cmd/notification-service/main.go"
timeout /t 2 /nobreak >nul

echo Starting API Gateway (Port 8000)...
start "API Gateway" cmd /c "go run ./cmd/api-gateway/main.go"

echo.
echo All services are starting...
echo.
echo Services:
echo - API Gateway:          http://localhost:8000
echo - Task Manager:         http://localhost:8001
echo - Image Processor:      http://localhost:8002
echo - Video Generator:      http://localhost:8003
echo - Subtitle Processor:   http://localhost:8004
echo - File Manager:         http://localhost:8005
echo - External API Proxy:   http://localhost:8006
echo - Notification Service: http://localhost:8007
echo.
echo Health Check: http://localhost:8000/health
echo.
echo Press any key to exit...
pause >nul