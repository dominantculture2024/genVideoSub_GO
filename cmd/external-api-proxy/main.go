package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type APIRequest struct {
	ID        string                 `json:"id"`
	URL       string                 `json:"url"`
	Method    string                 `json:"method"`
	Headers   map[string]string      `json:"headers"`
	Body      map[string]interface{} `json:"body"`
	Status    string                 `json:"status"`
	Response  *APIResponse           `json:"response,omitempty"`
	CreatedAt time.Time              `json:"created_at"`
	ExpiresAt time.Time              `json:"expires_at"`
}

type APIResponse struct {
	StatusCode int                    `json:"status_code"`
	Headers    map[string][]string    `json:"headers"`
	Body       map[string]interface{} `json:"body"`
	Error      string                 `json:"error,omitempty"`
}

type MemoryStore struct {
	requests sync.Map
	mu       sync.RWMutex
}

var store = &MemoryStore{}

func main() {
	// Start cleanup goroutine
	go cleanupExpiredRequests()

	r := gin.Default()

	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"status":  "healthy",
			"service": "external-api-proxy",
		})
	})

	r.POST("/proxy", proxyRequestHandler)
	r.GET("/requests/:id", getRequestHandler)
	r.GET("/requests", listRequestsHandler)

	log.Println("External API Proxy starting on :8006")
	log.Fatal(r.Run(":8006"))
}

func proxyRequestHandler(c *gin.Context) {
	var req struct {
		URL     string                 `json:"url" binding:"required"`
		Method  string                 `json:"method"`
		Headers map[string]string      `json:"headers"`
		Body    map[string]interface{} `json:"body"`
		Async   bool                   `json:"async"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// 設置默認值
	if req.Method == "" {
		req.Method = "POST"
	}
	if req.Headers == nil {
		req.Headers = make(map[string]string)
	}

	// 創建請求記錄
	apiReq := &APIRequest{
		ID:        uuid.New().String(),
		URL:       req.URL,
		Method:    req.Method,
		Headers:   req.Headers,
		Body:      req.Body,
		Status:    "pending",
		CreatedAt: time.Now(),
		ExpiresAt: time.Now().Add(1 * time.Hour), // 1小時後過期
	}

	store.requests.Store(apiReq.ID, apiReq)

	if req.Async {
		// 異步處理
		go processAPIRequest(apiReq)
		c.JSON(http.StatusAccepted, gin.H{
			"request_id": apiReq.ID,
			"status":     "processing",
		})
	} else {
		// 同步處理
		processAPIRequest(apiReq)
		c.JSON(http.StatusOK, apiReq)
	}
}

func getRequestHandler(c *gin.Context) {
	id := c.Param("id")
	value, exists := store.requests.Load(id)
	if !exists {
		c.JSON(http.StatusNotFound, gin.H{"error": "Request not found"})
		return
	}

	apiReq := value.(*APIRequest)
	c.JSON(http.StatusOK, apiReq)
}

func listRequestsHandler(c *gin.Context) {
	var requests []*APIRequest

	store.requests.Range(func(key, value interface{}) bool {
		apiReq := value.(*APIRequest)
		requests = append(requests, apiReq)
		return true
	})

	c.JSON(http.StatusOK, gin.H{
		"requests": requests,
		"count":    len(requests),
	})
}

func processAPIRequest(apiReq *APIRequest) {
	defer func() {
		if r := recover(); r != nil {
			apiReq.Status = "failed"
			apiReq.Response = &APIResponse{
				Error: fmt.Sprintf("Panic: %v", r),
			}
			store.requests.Store(apiReq.ID, apiReq)
			log.Printf("API request failed for %s: %v", apiReq.ID, r)
		}
	}()

	apiReq.Status = "processing"
	store.requests.Store(apiReq.ID, apiReq)

	// 準備請求體
	var bodyReader io.Reader
	if apiReq.Body != nil && len(apiReq.Body) > 0 {
		bodyBytes, err := json.Marshal(apiReq.Body)
		if err != nil {
			apiReq.Status = "failed"
			apiReq.Response = &APIResponse{
				Error: fmt.Sprintf("Failed to marshal body: %v", err),
			}
			store.requests.Store(apiReq.ID, apiReq)
			return
		}
		bodyReader = bytes.NewReader(bodyBytes)
	}

	// 創建HTTP請求
	req, err := http.NewRequest(apiReq.Method, apiReq.URL, bodyReader)
	if err != nil {
		apiReq.Status = "failed"
		apiReq.Response = &APIResponse{
			Error: fmt.Sprintf("Failed to create request: %v", err),
		}
		store.requests.Store(apiReq.ID, apiReq)
		return
	}

	// 設置請求頭
	for key, value := range apiReq.Headers {
		req.Header.Set(key, value)
	}

	// 如果有body且沒有設置Content-Type，則設置為JSON
	if bodyReader != nil && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}

	// 執行請求
	client := &http.Client{
		Timeout: 30 * time.Second,
	}

	log.Printf("Making API request to %s", apiReq.URL)
	resp, err := client.Do(req)
	if err != nil {
		apiReq.Status = "failed"
		apiReq.Response = &APIResponse{
			Error: fmt.Sprintf("Request failed: %v", err),
		}
		store.requests.Store(apiReq.ID, apiReq)
		return
	}
	defer resp.Body.Close()

	// 讀取響應體
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		apiReq.Status = "failed"
		apiReq.Response = &APIResponse{
			StatusCode: resp.StatusCode,
			Headers:    resp.Header,
			Error:      fmt.Sprintf("Failed to read response: %v", err),
		}
		store.requests.Store(apiReq.ID, apiReq)
		return
	}

	// 嘗試解析JSON響應
	var responseBody map[string]interface{}
	if len(respBody) > 0 {
		if err := json.Unmarshal(respBody, &responseBody); err != nil {
			// 如果不是JSON，則存儲為字符串
			responseBody = map[string]interface{}{
				"raw_response": string(respBody),
			}
		}
	}

	// 更新請求狀態
	apiReq.Status = "completed"
	apiReq.Response = &APIResponse{
		StatusCode: resp.StatusCode,
		Headers:    resp.Header,
		Body:       responseBody,
	}

	store.requests.Store(apiReq.ID, apiReq)
	log.Printf("API request completed for %s: %d", apiReq.ID, resp.StatusCode)
}

func cleanupExpiredRequests() {
	ticker := time.NewTicker(15 * time.Minute)
	defer ticker.Stop()

	for range ticker.C {
		now := time.Now()
		store.requests.Range(func(key, value interface{}) bool {
			apiReq := value.(*APIRequest)
			if now.After(apiReq.ExpiresAt) {
				store.requests.Delete(key)
				log.Printf("Cleaned up expired API request: %s", apiReq.ID)
			}
			return true
		})
	}
}

// 輔助函數：檢查URL是否有效
func isValidURL(url string) bool {
	return len(url) > 0 && (len(url) > 7 && (url[:7] == "http://" || url[:8] == "https://"))
}

// 輔助函數：設置默認請求頭
func setDefaultHeaders(headers map[string]string) {
	if headers["User-Agent"] == "" {
		headers["User-Agent"] = "External-API-Proxy/1.0"
	}
	if headers["Accept"] == "" {
		headers["Accept"] = "application/json"
	}
}

// 輔助函數：記錄請求詳情
func logRequestDetails(apiReq *APIRequest) {
	log.Printf("API Request Details - ID: %s, Method: %s, URL: %s", apiReq.ID, apiReq.Method, apiReq.URL)
	if len(apiReq.Headers) > 0 {
		log.Printf("Headers: %+v", apiReq.Headers)
	}
	if apiReq.Body != nil {
		log.Printf("Body: %+v", apiReq.Body)
	}
}