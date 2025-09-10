package main

import (
	"encoding/base64"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type ImageJob struct {
	ID          string    `json:"id"`
	ImageData   string    `json:"image_data"`
	Format      string    `json:"format"`
	Quality     int       `json:"quality"`
	Status      string    `json:"status"`
	ProcessedPath string  `json:"processed_path"`
	CreatedAt   time.Time `json:"created_at"`
	ExpiresAt   time.Time `json:"expires_at"`
}

type MemoryStore struct {
	jobs sync.Map
	mu   sync.RWMutex
}

var store = &MemoryStore{}

func main() {
	// 確保臨時目錄存在
	os.MkdirAll("./temp/images", 0755)

	// Start cleanup goroutine
	go cleanupExpiredJobs()

	r := gin.Default()

	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"status":  "healthy",
			"service": "image-processor",
		})
	})

	r.POST("/process", processImageHandler)
	r.GET("/jobs/:id", getJobHandler)

	log.Println("Image Processor starting on :8002")
	log.Fatal(r.Run(":8002"))
}

func processImageHandler(c *gin.Context) {
	var req struct {
		ImageData string `json:"image_data" binding:"required"`
		Format    string `json:"format"`
		Quality   int    `json:"quality"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// 設置默認值
	if req.Format == "" {
		req.Format = "jpeg"
	}
	if req.Quality == 0 {
		req.Quality = 85
	}

	job := &ImageJob{
		ID:        uuid.New().String(),
		ImageData: req.ImageData,
		Format:    req.Format,
		Quality:   req.Quality,
		Status:    "processing",
		CreatedAt: time.Now(),
		ExpiresAt: time.Now().Add(1 * time.Hour), // 1小時後過期
	}

	store.jobs.Store(job.ID, job)

	// 異步處理圖片
	go processImage(job)

	c.JSON(http.StatusAccepted, gin.H{
		"job_id": job.ID,
		"status": "processing",
	})
}

func getJobHandler(c *gin.Context) {
	id := c.Param("id")
	value, exists := store.jobs.Load(id)
	if !exists {
		c.JSON(http.StatusNotFound, gin.H{"error": "Job not found"})
		return
	}

	job := value.(*ImageJob)
	c.JSON(http.StatusOK, job)
}

func processImage(job *ImageJob) {
	defer func() {
		if r := recover(); r != nil {
			job.Status = "failed"
			store.jobs.Store(job.ID, job)
			log.Printf("Image processing failed for job %s: %v", job.ID, r)
		}
	}()

	// 解碼 base64 圖片
	var imageData []byte
	var err error

	if strings.HasPrefix(job.ImageData, "data:image/") {
		// 處理 data URL 格式
		parts := strings.Split(job.ImageData, ",")
		if len(parts) != 2 {
			job.Status = "failed"
			store.jobs.Store(job.ID, job)
			return
		}
		imageData, err = base64.StdEncoding.DecodeString(parts[1])
	} else {
		// 直接 base64 編碼
		imageData, err = base64.StdEncoding.DecodeString(job.ImageData)
	}

	if err != nil {
		job.Status = "failed"
		store.jobs.Store(job.ID, job)
		log.Printf("Failed to decode image for job %s: %v", job.ID, err)
		return
	}

	// 保存處理後的圖片
	filename := fmt.Sprintf("%s.%s", job.ID, job.Format)
	filePath := filepath.Join("./temp/images", filename)

	file, err := os.Create(filePath)
	if err != nil {
		job.Status = "failed"
		store.jobs.Store(job.ID, job)
		log.Printf("Failed to create file for job %s: %v", job.ID, err)
		return
	}
	defer file.Close()

	_, err = file.Write(imageData)
	if err != nil {
		job.Status = "failed"
		store.jobs.Store(job.ID, job)
		log.Printf("Failed to write file for job %s: %v", job.ID, err)
		return
	}

	job.Status = "completed"
	job.ProcessedPath = filePath
	store.jobs.Store(job.ID, job)

	log.Printf("Image processing completed for job %s", job.ID)
}

func cleanupExpiredJobs() {
	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()

	for range ticker.C {
		now := time.Now()
		store.jobs.Range(func(key, value interface{}) bool {
			job := value.(*ImageJob)
			if now.After(job.ExpiresAt) {
				// 刪除臨時文件
				if job.ProcessedPath != "" {
					os.Remove(job.ProcessedPath)
				}
				store.jobs.Delete(key)
				log.Printf("Cleaned up expired job: %s", job.ID)
			}
			return true
		})
	}
}