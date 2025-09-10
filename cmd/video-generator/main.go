package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type VideoJob struct {
	ID            string    `json:"id"`
	ExternalJobID string    `json:"external_job_id"`
	ImageURL      string    `json:"image_url"`
	Prompt        string    `json:"prompt"`
	Duration      int       `json:"duration"`
	Status        string    `json:"status"`
	ResultURL     string    `json:"result_url"`
	LocalPath     string    `json:"local_path"`
	APIResponse   map[string]interface{} `json:"api_response"`
	CreatedAt     time.Time `json:"created_at"`
	ExpiresAt     time.Time `json:"expires_at"`
}

type MemoryStore struct {
	jobs sync.Map
	mu   sync.RWMutex
}

var store = &MemoryStore{}

func main() {
	// 確保輸出目錄存在
	os.MkdirAll("./temp/videos", 0755)

	// Start cleanup goroutine
	go cleanupExpiredJobs()

	r := gin.Default()

	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"status":  "healthy",
			"service": "video-generator",
		})
	})

	r.POST("/generate", generateVideoHandler)
	r.GET("/status/:jobId", getJobStatusHandler)
	r.GET("/jobs/:id", getJobHandler)

	log.Println("Video Generator starting on :8003")
	log.Fatal(r.Run(":8003"))
}

func generateVideoHandler(c *gin.Context) {
	var req struct {
		ImageURL string `json:"image_url" binding:"required"`
		Prompt   string `json:"prompt" binding:"required"`
		Duration int    `json:"duration"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// 設置默認值
	if req.Duration == 0 {
		req.Duration = 5
	}

	job := &VideoJob{
		ID:        uuid.New().String(),
		ImageURL:  req.ImageURL,
		Prompt:    req.Prompt,
		Duration:  req.Duration,
		Status:    "pending",
		CreatedAt: time.Now(),
		ExpiresAt: time.Now().Add(6 * time.Hour), // 6小時後過期
	}

	store.jobs.Store(job.ID, job)

	// 異步處理影片生成
	go processVideoGeneration(job)

	c.JSON(http.StatusAccepted, gin.H{
		"job_id": job.ID,
		"status": "pending",
	})
}

func getJobStatusHandler(c *gin.Context) {
	jobId := c.Param("jobId")
	value, exists := store.jobs.Load(jobId)
	if !exists {
		c.JSON(http.StatusNotFound, gin.H{"error": "Job not found"})
		return
	}

	job := value.(*VideoJob)
	c.JSON(http.StatusOK, gin.H{
		"job_id": job.ID,
		"status": job.Status,
		"result_url": job.ResultURL,
		"local_path": job.LocalPath,
	})
}

func getJobHandler(c *gin.Context) {
	id := c.Param("id")
	value, exists := store.jobs.Load(id)
	if !exists {
		c.JSON(http.StatusNotFound, gin.H{"error": "Job not found"})
		return
	}

	job := value.(*VideoJob)
	c.JSON(http.StatusOK, job)
}

func processVideoGeneration(job *VideoJob) {
	defer func() {
		if r := recover(); r != nil {
			job.Status = "failed"
			store.jobs.Store(job.ID, job)
			log.Printf("Video generation failed for job %s: %v", job.ID, r)
		}
	}()

	job.Status = "processing"
	store.jobs.Store(job.ID, job)

	// 模擬外部API調用
	// 在實際實現中，這裡會調用真實的影片生成API
	if err := callExternalVideoAPI(job); err != nil {
		job.Status = "failed"
		store.jobs.Store(job.ID, job)
		log.Printf("External API call failed for job %s: %v", job.ID, err)
		return
	}

	// 模擬下載生成的影片
	if err := downloadGeneratedVideo(job); err != nil {
		job.Status = "failed"
		store.jobs.Store(job.ID, job)
		log.Printf("Video download failed for job %s: %v", job.ID, err)
		return
	}

	job.Status = "completed"
	store.jobs.Store(job.ID, job)
	log.Printf("Video generation completed for job %s", job.ID)
}

func callExternalVideoAPI(job *VideoJob) error {
	// 模擬外部API調用
	// 在實際實現中，這裡會構建真實的API請求
	payload := map[string]interface{}{
		"image_url": job.ImageURL,
		"prompt":    job.Prompt,
		"duration":  job.Duration,
	}

	jsonData, _ := json.Marshal(payload)
	log.Printf("Simulating external API call for job %s with payload: %s", job.ID, string(jsonData))

	// 模擬API響應
	time.Sleep(2 * time.Second) // 模擬處理時間

	// 模擬成功響應
	job.ExternalJobID = fmt.Sprintf("ext_%s", job.ID)
	job.APIResponse = map[string]interface{}{
		"status":     "success",
		"job_id":     job.ExternalJobID,
		"result_url": fmt.Sprintf("https://mock-api.com/videos/%s.mp4", job.ExternalJobID),
	}

	return nil
}

func downloadGeneratedVideo(job *VideoJob) error {
	// 模擬從外部API下載影片
	// 在實際實現中，這裡會從真實的URL下載影片文件

	if job.APIResponse == nil {
		return fmt.Errorf("no API response available")
	}

	resultURL, ok := job.APIResponse["result_url"].(string)
	if !ok {
		return fmt.Errorf("invalid result URL in API response")
	}

	job.ResultURL = resultURL

	// 模擬下載過程
	log.Printf("Simulating video download from %s for job %s", resultURL, job.ID)
	time.Sleep(3 * time.Second) // 模擬下載時間

	// 創建模擬的影片文件
	filename := fmt.Sprintf("%s.mp4", job.ID)
	localPath := filepath.Join("./temp/videos", filename)

	// 創建一個模擬的影片文件（實際應該是下載的內容）
	mockVideoContent := []byte("Mock video content for job " + job.ID)
	if err := os.WriteFile(localPath, mockVideoContent, 0644); err != nil {
		return fmt.Errorf("failed to save video file: %v", err)
	}

	job.LocalPath = localPath
	log.Printf("Video downloaded and saved to %s for job %s", localPath, job.ID)

	return nil
}

// 實際的HTTP下載函數（供參考）
func downloadFile(url, filepath string) error {
	resp, err := http.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("bad status: %s", resp.Status)
	}

	out, err := os.Create(filepath)
	if err != nil {
		return err
	}
	defer out.Close()

	_, err = io.Copy(out, resp.Body)
	return err
}

// 實際的HTTP POST請求函數（供參考）
func makeAPIRequest(url string, payload interface{}) (*http.Response, error) {
	jsonData, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	resp, err := http.Post(url, "application/json", bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}

	return resp, nil
}

func cleanupExpiredJobs() {
	ticker := time.NewTicker(15 * time.Minute)
	defer ticker.Stop()

	for range ticker.C {
		now := time.Now()
		store.jobs.Range(func(key, value interface{}) bool {
			job := value.(*VideoJob)
			if now.After(job.ExpiresAt) {
				// 刪除本地文件
				if job.LocalPath != "" {
					os.Remove(job.LocalPath)
				}
				store.jobs.Delete(key)
				log.Printf("Cleaned up expired job: %s", job.ID)
			}
			return true
		})
	}
}