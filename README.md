# GenVideoSub_Go - 極簡部署微服務架構

## 項目概述

這是一個基於Go語言的影片字幕生成微服務系統，採用極簡部署方式，支持POC/Demo環境。系統使用全內存存儲（sync.Map）和本地文件系統，無需外部數據庫依賴。

## 架構設計

### 微服務組件

1. **API Gateway** (Port 8000) - 統一入口和路由
2. **Task Manager** (Port 8001) - 任務管理和狀態追蹤
3. **Image Processor** (Port 8002) - 圖片處理服務
4. **Video Generator** (Port 8003) - 影片生成服務
5. **Subtitle Processor** (Port 8004) - 字幕處理服務
6. **File Manager** (Port 8005) - 文件管理服務
7. **External API Proxy** (Port 8006) - 外部API代理服務
8. **Notification Service** (Port 8007) - 通知服務

### 技術特點

- ✅ **零依賴部署** - 無需PostgreSQL、Redis等外部服務
- ✅ **全內存存儲** - 使用Go sync.Map實現高性能內存存儲
- ✅ **本地文件系統** - 文件存儲在./temp目錄
- ✅ **自動過期清理** - 內存數據和文件自動清理機制
- ✅ **Docker支持** - 完整的容器化部署方案
- ✅ **健康檢查** - 每個服務都提供健康檢查接口

## 快速開始

### 方式一：直接運行

```bash
# 1. 安裝依賴
go mod tidy

# 2. 啟動所有服務
./start-services.bat

# 或者手動啟動單個服務
go run ./cmd/api-gateway/main.go
```

### 方式二：Docker部署

```bash
# 1. 構建並啟動所有服務
docker-compose up --build

# 2. 後台運行
docker-compose up -d --build

# 3. 查看日誌
docker-compose logs -f

# 4. 停止服務
docker-compose down
```

## API接口

### 主要端點

#### 1. 生成影片 (POST /api/v1/generate-video)

```json
{
  "image_url": "https://example.com/image.jpg",
  "subtitle_text": "Hello World",
  "duration": 5,
  "send_to_external": true,
  "external_api_url": "https://webhook.site/xxx"
}
```

#### 2. 簡單影片生成 (POST /api/v1/test/simple-video)

```json
{
  "image_data": "base64_encoded_image",
  "subtitle_text": "測試字幕",
  "duration": 3
}
```

#### 3. 任務狀態查詢 (GET /api/v1/status/{task_id})

#### 4. 文件下載 (GET /api/v1/download/{task_id})

### 健康檢查

所有服務都提供健康檢查接口：

```bash
curl http://localhost:8000/health  # API Gateway
curl http://localhost:8001/health  # Task Manager
curl http://localhost:8002/health  # Image Processor
# ... 其他服務
```

## 項目結構

```
genVideoSub_Go/
├── cmd/                          # 各微服務入口
│   ├── api-gateway/
│   ├── task-manager/
│   ├── image-processor/
│   ├── video-generator/
│   ├── subtitle-processor/
│   ├── file-manager/
│   ├── external-api-proxy/
│   └── notification-service/
├── temp/                         # 臨時文件存儲
│   ├── images/
│   ├── videos/
│   ├── subtitled/
│   ├── uploads/
│   ├── downloads/
│   └── processed/
├── docker-compose.yml            # Docker Compose配置
├── Dockerfile.*                  # 各服務Dockerfile
├── start-services.bat           # 快速啟動腳本
├── create-dockerfiles.bat       # Dockerfile生成腳本
├── go.mod                       # Go模塊定義
└── README.md                    # 項目說明
```

## 內存存儲設計

### 數據結構

每個服務使用`sync.Map`實現線程安全的內存存儲：

```go
type MemoryStore struct {
    data sync.Map
    mu   sync.RWMutex
}
```

### 過期機制

- **任務數據**: 30分鐘自動過期
- **文件數據**: 24小時自動過期
- **API請求**: 1小時自動過期
- **通知記錄**: 24小時自動過期

### 清理策略

每個服務都有獨立的清理goroutine，定期清理過期數據和文件。

## 配置說明

### 環境變量

```bash
# Gin模式
GIN_MODE=release

# 服務URL配置（Docker環境）
TASK_MANAGER_URL=http://task-manager:8001
IMAGE_PROCESSOR_URL=http://image-processor:8002
VIDEO_GENERATOR_URL=http://video-generator:8003
# ... 其他服務URL
```

### 端口配置

| 服務 | 端口 | 說明 |
|------|------|------|
| API Gateway | 8000 | 主入口 |
| Task Manager | 8001 | 任務管理 |
| Image Processor | 8002 | 圖片處理 |
| Video Generator | 8003 | 影片生成 |
| Subtitle Processor | 8004 | 字幕處理 |
| File Manager | 8005 | 文件管理 |
| External API Proxy | 8006 | 外部API |
| Notification Service | 8007 | 通知服務 |

## 測試示例

### 1. 健康檢查

```bash
curl http://localhost:8000/health
```

### 2. 上傳文件

```bash
curl -X POST -F "file=@test.jpg" http://localhost:8005/upload
```

### 3. 生成影片

```bash
curl -X POST http://localhost:8000/api/v1/generate-video \
  -H "Content-Type: application/json" \
  -d '{
    "image_url": "https://example.com/test.jpg",
    "subtitle_text": "測試字幕",
    "duration": 5
  }'
```

### 4. 查詢任務狀態

```bash
curl http://localhost:8000/api/v1/status/{task_id}
```

## 開發說明

### 添加新服務

1. 在`cmd/`目錄下創建新服務目錄
2. 實現服務邏輯和API接口
3. 添加對應的Dockerfile
4. 更新docker-compose.yml
5. 在API Gateway中添加路由

### 擴展存儲

如需持久化存儲，可以：

1. 添加SQLite支持（輕量級）
2. 集成Redis（高性能緩存）
3. 連接PostgreSQL（完整數據庫）

### 監控和日誌

- 所有服務使用標準Go log包
- 支持Docker logs查看
- 可集成Prometheus監控

## 部署建議

### 開發環境

```bash
# 直接運行，便於調試
./start-services.bat
```

### 測試環境

```bash
# Docker Compose，隔離環境
docker-compose up --build
```

### 生產環境

建議升級為：
- 使用PostgreSQL替代內存存儲
- 添加Redis緩存層
- 配置負載均衡
- 添加監控和告警

## 故障排除

### 常見問題

1. **端口衝突**: 修改docker-compose.yml中的端口映射
2. **內存不足**: 調整過期時間和清理頻率
3. **文件權限**: 確保./temp目錄有寫入權限
4. **服務無法啟動**: 檢查Go版本和依賴

### 日誌查看

```bash
# Docker環境
docker-compose logs -f [service_name]

# 直接運行
# 查看各服務窗口輸出
```

## 許可證

MIT License

## 貢獻

歡迎提交Issue和Pull Request！