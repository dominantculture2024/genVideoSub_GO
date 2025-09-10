package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type SubtitleJob struct {
	ID           string    `json:"id"`
	VideoURL     string    `json:"video_url"`
	SubtitleText string    `json:"subtitle_text"`
	Position     string    `json:"position"`
	FontSize     int       `json:"font_size"`
	FontColor    string    `json:"font_color"`
	Status       string    `json:"status"`
	OutputPath   string    `json:"output_path"`
	CreatedAt    time.Time `json:"created_at"`
	ExpiresAt    time.Time `json:"expires_at"`
}

type MemoryStore struct {
	jobs sync.Map
	mu   sync.RWMutex
}

var store = &MemoryStore{}

func main() {
	// 確保輸出目錄存在
	os.MkdirAll("./temp/subtitled", 0755)

	// Start cleanup goroutine
	go cleanupExpiredJobs()

	r := gin.Default()

	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"status":  "healthy",
			"service": "subtitle-processor",
		})
	})

	r.POST("/add-subtitle", addSubtitleHandler)
	r.POST("/create-video", createVideoHandler)
	r.GET("/jobs/:id", getJobHandler)

	log.Println("Subtitle Processor starting on :8004")
	log.Fatal(r.Run(":8004"))
}

func addSubtitleHandler(c *gin.Context) {
	var req struct {
		VideoURL     string `json:"video_url" binding:"required"`
		SubtitleText string `json:"subtitle_text" binding:"required"`
		Position     string `json:"position"`
		FontSize     int    `json:"font_size"`
		FontColor    string `json:"font_color"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// 設置默認值
	if req.Position == "" {
		req.Position = "bottom"
	}
	if req.FontSize == 0 {
		req.FontSize = 24
	}
	if req.FontColor == "" {
		req.FontColor = "white"
	}

	job := &SubtitleJob{
		ID:           uuid.New().String(),
		VideoURL:     req.VideoURL,
		SubtitleText: req.SubtitleText,
		Position:     req.Position,
		FontSize:     req.FontSize,
		FontColor:    req.FontColor,
		Status:       "processing",
		CreatedAt:    time.Now(),
		ExpiresAt:    time.Now().Add(30 * time.Minute), // 30分鐘後過期
	}

	store.jobs.Store(job.ID, job)

	// 異步處理字幕添加
	go processSubtitleAddition(job)

	c.JSON(http.StatusAccepted, gin.H{
		"job_id": job.ID,
		"status": "processing",
	})
}

func createVideoHandler(c *gin.Context) {
	var req struct {
		ImagePath    string `json:"image_path" binding:"required"`
		SubtitleText string `json:"subtitle_text" binding:"required"`
		Position     string `json:"position"`
		FontSize     int    `json:"font_size"`
		FontColor    string `json:"font_color"`
		Duration     int    `json:"duration"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// 設置默認值
	if req.Position == "" {
		req.Position = "bottom"
	}
	if req.FontSize == 0 {
		req.FontSize = 24
	}
	if req.FontColor == "" {
		req.FontColor = "white"
	}
	if req.Duration == 0 {
		req.Duration = 5
	}

	job := &SubtitleJob{
		ID:           uuid.New().String(),
		VideoURL:     req.ImagePath, // 重用字段存儲圖片路徑
		SubtitleText: req.SubtitleText,
		Position:     req.Position,
		FontSize:     req.FontSize,
		FontColor:    req.FontColor,
		Status:       "processing",
		CreatedAt:    time.Now(),
		ExpiresAt:    time.Now().Add(30 * time.Minute),
	}

	store.jobs.Store(job.ID, job)

	// 異步處理影片創建
	go processVideoCreation(job, req.Duration)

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

	job := value.(*SubtitleJob)
	c.JSON(http.StatusOK, job)
}

func processSubtitleAddition(job *SubtitleJob) {
	defer func() {
		if r := recover(); r != nil {
			job.Status = "failed"
			store.jobs.Store(job.ID, job)
			log.Printf("Subtitle addition failed for job %s: %v", job.ID, r)
		}
	}()

	// 模擬FFmpeg字幕添加
	outputPath := filepath.Join("./temp/subtitled", fmt.Sprintf("%s_subtitled.mp4", job.ID))

	if err := addSubtitleWithFFmpeg(job.VideoURL, job.SubtitleText, job.Position, job.FontSize, job.FontColor, outputPath); err != nil {
		job.Status = "failed"
		store.jobs.Store(job.ID, job)
		log.Printf("FFmpeg subtitle addition failed for job %s: %v", job.ID, err)
		return
	}

	job.Status = "completed"
	job.OutputPath = outputPath
	store.jobs.Store(job.ID, job)
	log.Printf("Subtitle addition completed for job %s", job.ID)
}

func processVideoCreation(job *SubtitleJob, duration int) {
	defer func() {
		if r := recover(); r != nil {
			job.Status = "failed"
			store.jobs.Store(job.ID, job)
			log.Printf("Video creation failed for job %s: %v", job.ID, r)
		}
	}()

	// 模擬從圖片創建影片並添加字幕
	outputPath := filepath.Join("./temp/subtitled", fmt.Sprintf("%s_video.mp4", job.ID))

	if err := createVideoFromImageWithSubtitle(job.VideoURL, job.SubtitleText, job.Position, job.FontSize, job.FontColor, duration, outputPath); err != nil {
		job.Status = "failed"
		store.jobs.Store(job.ID, job)
		log.Printf("Video creation failed for job %s: %v", job.ID, err)
		return
	}

	job.Status = "completed"
	job.OutputPath = outputPath
	store.jobs.Store(job.ID, job)
	log.Printf("Video creation completed for job %s", job.ID)
}

func addSubtitleWithFFmpeg(videoPath, subtitleText, position string, fontSize int, fontColor, outputPath string) error {
	// 模擬FFmpeg命令執行
	// 實際命令類似：ffmpeg -i input.mp4 -vf "drawtext=text='Hello':fontcolor=white:fontsize=24:x=(w-text_w)/2:y=h-th-10" output.mp4

	log.Printf("Simulating FFmpeg subtitle addition: %s -> %s", videoPath, outputPath)
	log.Printf("Subtitle: '%s', Position: %s, FontSize: %d, Color: %s", subtitleText, position, fontSize, fontColor)

	// 模擬處理時間
	time.Sleep(2 * time.Second)

	// 創建模擬輸出文件
	mockContent := fmt.Sprintf("Mock subtitled video: %s with subtitle: %s", videoPath, subtitleText)
	if err := os.WriteFile(outputPath, []byte(mockContent), 0644); err != nil {
		return fmt.Errorf("failed to create output file: %v", err)
	}

	return nil
}

func createVideoFromImageWithSubtitle(imagePath, subtitleText, position string, fontSize int, fontColor string, duration int, outputPath string) error {
	// 模擬從圖片創建影片並添加字幕的FFmpeg命令
	// 實際命令類似：ffmpeg -loop 1 -i image.jpg -t 5 -vf "drawtext=text='Hello':fontcolor=white:fontsize=24:x=(w-text_w)/2:y=h-th-10" output.mp4

	log.Printf("Simulating video creation from image: %s -> %s", imagePath, outputPath)
	log.Printf("Duration: %ds, Subtitle: '%s', Position: %s, FontSize: %d, Color: %s", duration, subtitleText, position, fontSize, fontColor)

	// 模擬處理時間
	time.Sleep(3 * time.Second)

	// 創建模擬輸出文件
	mockContent := fmt.Sprintf("Mock video from image: %s, duration: %ds, subtitle: %s", imagePath, duration, subtitleText)
	if err := os.WriteFile(outputPath, []byte(mockContent), 0644); err != nil {
		return fmt.Errorf("failed to create output file: %v", err)
	}

	return nil
}

// 實際的FFmpeg命令執行函數（供參考）
func executeFFmpegCommand(args []string) error {
	cmd := exec.Command("ffmpeg", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	log.Printf("Executing FFmpeg command: %s", cmd.String())
	return cmd.Run()
}

// 構建字幕添加的FFmpeg參數（供參考）
func buildSubtitleFFmpegArgs(inputPath, subtitleText, position string, fontSize int, fontColor, outputPath string) []string {
	var yPosition string
	switch position {
	case "top":
		yPosition = "10"
	case "middle":
		yPosition = "(h-text_h)/2"
	case "bottom":
		yPosition = "h-text_h-10"
	default:
		yPosition = "h-text_h-10"
	}

	drawtext := fmt.Sprintf("drawtext=text='%s':fontcolor=%s:fontsize=%d:x=(w-text_w)/2:y=%s",
		subtitleText, fontColor, fontSize, yPosition)

	return []string{
		"-i", inputPath,
		"-vf", drawtext,
		"-c:a", "copy",
		"-y", // 覆蓋輸出文件
		outputPath,
	}
}

func cleanupExpiredJobs() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()

	for range ticker.C {
		now := time.Now()
		store.jobs.Range(func(key, value interface{}) bool {
			job := value.(*SubtitleJob)
			if now.After(job.ExpiresAt) {
				// 刪除輸出文件
				if job.OutputPath != "" {
					os.Remove(job.OutputPath)
				}
				store.jobs.Delete(key)
				log.Printf("Cleaned up expired job: %s", job.ID)
			}
			return true
		})
	}
}