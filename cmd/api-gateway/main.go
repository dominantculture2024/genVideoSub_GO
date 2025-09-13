package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

func main() {
	r := gin.Default()

	// Health check
	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"status":  "healthy",
			"service": "api-gateway",
		})
	})

	// API routes
	v1 := r.Group("/api/v1")
	{
		v1.POST("/generate-video", generateVideoHandler)
		v1.GET("/status/:taskId", getStatusHandler)
		v1.GET("/download/:taskId", downloadHandler)
		v1.POST("/test/simple-video", simpleVideoHandler)
		v1.POST("/test/test-video", testVideoHandler)
		v1.POST("/external-request", externalVideoRequestHandler)
		v1.GET("/external-request/:id/status", getTaskStatusHandler)
	}

	// Direct subtitle processing endpoint
	r.POST("/add-subtitle", addSubtitleHandler)

	log.Println("API Gateway starting on :8000")
	log.Fatal(r.Run(":8000"))
}

type VideoRequest struct {
	ImagePath    string `json:"image_path"`
	SubtitleText string `json:"subtitle_text"`
}

func generateVideoHandler(c *gin.Context) {
	var req VideoRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Call Video Generator service
	videoGenReq := map[string]interface{}{
		"image_path": req.ImagePath,
		"prompt":     req.SubtitleText,
	}

	reqBody, _ := json.Marshal(videoGenReq)
	resp, err := http.Post("http://localhost:8003/generate-from-image", "application/json", bytes.NewBuffer(reqBody))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to call video generator: " + err.Error()})
		return
	}
	defer resp.Body.Close()

	var result map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to decode response: " + err.Error()})
		return
	}

	if resp.StatusCode != http.StatusOK {
		c.JSON(resp.StatusCode, gin.H{"error": "Video generator error: " + fmt.Sprintf("%v", result)})
		return
	}

	// Return the response from Video Generator
	c.JSON(http.StatusOK, gin.H{
		"message":      "Video generation started",
		"job_id":       result["job_id"],
		"status":       result["status"],
		"download_url": fmt.Sprintf("http://localhost:8003/download/%s", result["job_id"]),
	})
}

func getStatusHandler(c *gin.Context) {
	taskId := c.Param("taskId")
	
	// 獲取真實的任務狀態
	task, exists := taskStore.GetTaskStatus(taskId)
	if !exists {
		log.Printf("Task not found: %s", taskId)
		c.JSON(http.StatusNotFound, gin.H{"error": "Task not found", "task_id": taskId})
		return
	}
	
	// 返回完整的任務狀態信息
	response := gin.H{
		"task_id": taskId,
		"status": task.Status,
		"progress": task.Progress,
		"current_step": task.CurrentStep,
	}
	
	// 如果有video_job_id，添加到響應中
	if task.VideoJobID != "" {
		response["video_job_id"] = task.VideoJobID
	}
	
	// 如果有subtitle_job_id，添加到響應中
	if task.SubtitleJobID != "" {
		response["subtitle_job_id"] = task.SubtitleJobID
	}
	
	// 如果有下載URL，添加到響應中
	if task.DownloadURL != "" {
		response["download_url"] = task.DownloadURL
	}
	
	// 如果有錯誤信息，添加到響應中
	if task.ErrorMessage != "" {
		response["error_message"] = task.ErrorMessage
	}
	
	c.JSON(http.StatusOK, response)
}

func downloadHandler(c *gin.Context) {
	taskId := c.Param("taskId")
	
	// 獲取任務狀態以找到正確的SubtitleJobID
	task, exists := taskStore.GetTaskStatus(taskId)
	if !exists {
		log.Printf("Task not found: %s", taskId)
		c.JSON(http.StatusNotFound, gin.H{"error": "Task not found", "task_id": taskId})
		return
	}
	
	// 使用SubtitleJobID來構建文件路徑
	subtitleJobID := task.SubtitleJobID
	if subtitleJobID == "" {
		log.Printf("No subtitle job ID found for task: %s", taskId)
		c.JSON(http.StatusNotFound, gin.H{"error": "Subtitle job ID not found", "task_id": taskId})
		return
	}
	
	// 構建字幕視頻文件路徑 - 使用正確的SubtitleJobID
	subtitledVideoPath := filepath.Join("..", "subtitle-processor", "temp", "subtitled", subtitleJobID+"_subtitled.mp4")
	
	// 檢查文件是否存在
	if _, err := os.Stat(subtitledVideoPath); os.IsNotExist(err) {
		log.Printf("Video file not found at path: %s (subtitle job ID: %s)", subtitledVideoPath, subtitleJobID)
		c.JSON(http.StatusNotFound, gin.H{"error": "Video file not found", "path": subtitledVideoPath, "subtitle_job_id": subtitleJobID})
		return
	}
	
	log.Printf("Serving video file: %s (subtitle job ID: %s)", subtitledVideoPath, subtitleJobID)
	
	// 設置響應頭進行文件下載
	c.Header("Content-Description", "File Transfer")
	c.Header("Content-Transfer-Encoding", "binary")
	c.Header("Content-Disposition", "attachment; filename="+taskId+"_subtitled.mp4")
	c.Header("Content-Type", "video/mp4")
	
	// 提供文件下載
	c.File(subtitledVideoPath)
}

type SimpleVideoRequest struct {
	ImageURL     string `json:"image_url"`
	SubtitleText string `json:"subtitle_text"`
}

type TestVideoRequest struct {
	TestInfo     string `json:"test_info"`
	SubtitleText string `json:"subtitle_text"`
	BackgroundColor string `json:"background_color,omitempty"` // 可選背景顏色，預設為藍色
}

func simpleVideoHandler(c *gin.Context) {
	var req SimpleVideoRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Call Video Generator service for simple video generation
	simpleVideoReq := map[string]interface{}{
		"image_path": req.ImageURL,
		"prompt":     req.SubtitleText,
	}

	reqBody, _ := json.Marshal(simpleVideoReq)
	resp, err := http.Post("http://localhost:8003/generate-from-image", "application/json", bytes.NewBuffer(reqBody))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to call video generator: " + err.Error()})
		return
	}
	defer resp.Body.Close()

	var result map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to decode response: " + err.Error()})
		return
	}

	if resp.StatusCode != http.StatusOK {
		c.JSON(resp.StatusCode, gin.H{"error": "Video generator error: " + fmt.Sprintf("%v", result)})
		return
	}

	// Return the response from Video Generator
	c.JSON(http.StatusOK, gin.H{
		"message":      "Video generation started",
		"job_id":       result["job_id"],
		"status":       result["status"],
		"download_url": fmt.Sprintf("http://localhost:8003/download/%s", result["job_id"]),
	})
}

func createTempDirs() {
	dirs := []string{"temp/downloads", "temp/images", "temp/processed", "temp/videos", "temp/subtitled", "temp/uploads"}
	for _, dir := range dirs {
		os.MkdirAll(dir, 0755)
	}
}

func downloadImage(imageURL, taskID string) (string, error) {
	log.Printf("Downloading image for task %s from URL: %s", taskID, imageURL)
	
	// Check if it's a local file path (starts with file:// or is an absolute path)
	if strings.HasPrefix(imageURL, "file://") {
		// Remove file:// prefix and handle local file
		localPath := strings.TrimPrefix(imageURL, "file://")
		// Handle Windows drive letters (remove leading slash if present)
		if len(localPath) > 0 && localPath[0] == '/' && len(localPath) > 3 && localPath[2] == ':' {
			localPath = localPath[1:] // Remove leading slash for Windows paths like /C:/...
		}
		// Convert forward slashes to backslashes for Windows
		localPath = filepath.FromSlash(localPath)
		log.Printf("Processing local file: %s", localPath)
		return copyLocalImage(localPath, taskID)
	} else if filepath.IsAbs(imageURL) {
		// Direct absolute path
		log.Printf("Processing absolute path: %s", imageURL)
		return copyLocalImage(imageURL, taskID)
	}

	// Handle HTTP/HTTPS URLs
	log.Printf("Downloading from HTTP/HTTPS URL: %s", imageURL)
	resp, err := http.Get(imageURL)
	if err != nil {
		log.Printf("Failed to download image from %s: %v", imageURL, err)
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		log.Printf("HTTP download failed with status %d for URL: %s", resp.StatusCode, imageURL)
		return "", fmt.Errorf("failed to download image: status %d", resp.StatusCode)
	}

	// Save image to temp/downloads
	imagePath := filepath.Join("temp", "downloads", taskID+"_image.png")
	log.Printf("Saving downloaded image to: %s", imagePath)
	file, err := os.Create(imagePath)
	if err != nil {
		log.Printf("Failed to create file %s: %v", imagePath, err)
		return "", err
	}
	defer file.Close()

	_, err = io.Copy(file, resp.Body)
	if err != nil {
		log.Printf("Failed to copy image data to file %s: %v", imagePath, err)
		return "", err
	}

	log.Printf("Image downloaded successfully to: %s", imagePath)
	return imagePath, nil
}

func copyLocalImage(sourcePath, taskID string) (string, error) {
	// Check if source file exists
	if _, err := os.Stat(sourcePath); os.IsNotExist(err) {
		return "", fmt.Errorf("local image file does not exist: %s", sourcePath)
	}

	// Open source file
	srcFile, err := os.Open(sourcePath)
	if err != nil {
		return "", fmt.Errorf("failed to open source image: %v", err)
	}
	defer srcFile.Close()

	// Create destination path
	imagePath := filepath.Join("temp", "downloads", taskID+"_image.png")
	dstFile, err := os.Create(imagePath)
	if err != nil {
		return "", fmt.Errorf("failed to create destination file: %v", err)
	}
	defer dstFile.Close()

	// Copy file
	_, err = io.Copy(dstFile, srcFile)
	if err != nil {
		return "", fmt.Errorf("failed to copy image file: %v", err)
	}

	return imagePath, nil
}

func processImage(imagePath, taskID string) (string, error) {
	// For now, just copy the image to processed directory
	processedPath := filepath.Join("temp", "processed", taskID+"_processed.png")
	
	srcFile, err := os.Open(imagePath)
	if err != nil {
		return "", err
	}
	defer srcFile.Close()

	dstFile, err := os.Create(processedPath)
	if err != nil {
		return "", err
	}
	defer dstFile.Close()

	_, err = io.Copy(dstFile, srcFile)
	if err != nil {
		return "", err
	}

	return processedPath, nil
}

func generateVideo(imagePath, taskID string) (string, error) {
	// Create video from image using FFmpeg
	videoPath := filepath.Join("temp", "videos", taskID+"_video.mp4")
	
	// Get image dimensions first
	width, height, err := getImageDimensions(imagePath)
	if err != nil {
		return "", fmt.Errorf("failed to get image dimensions: %v", err)
	}
	
	log.Printf("Original image dimensions: %dx%d", width, height)
	
	// FFmpeg command to create video from image maintaining original aspect ratio
	// No scaling or padding - keep original dimensions
	cmd := exec.Command("ffmpeg", 
		"-y", // overwrite output file
		"-loop", "1",
		"-i", imagePath,
		"-t", "5", // 5 seconds duration
		"-pix_fmt", "yuv420p",
		"-r", "30", // 30 fps
		"-crf", "20", // constant rate factor for quality
		"-preset", "medium", // encoding preset
		videoPath)
	
	log.Printf("Executing FFmpeg command: %s", cmd.String())
	
	// Execute command
	output, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("FFmpeg error: %v, output: %s", err, string(output))
	}
	
	log.Printf("Video generated successfully: %s with dimensions %dx%d", videoPath, width, height)
	return videoPath, nil
}

func addSubtitles(videoPath, subtitleText, taskID string) (string, error) {
	// Call Subtitle Processor service to add subtitles
	reqBody := map[string]interface{}{
		"video_path":    videoPath,
		"subtitle_text": subtitleText,
		"position":      "bottom",
		"font_size":     32,
		"font_color":    "white",
	}
	
	jsonData, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("failed to marshal request: %v", err)
	}
	
	// Make HTTP request to Subtitle Processor service
	resp, err := http.Post("http://localhost:9002/add-subtitle", "application/json", bytes.NewBuffer(jsonData))
	if err != nil {
		return "", fmt.Errorf("failed to call subtitle processor: %v", err)
	}
	defer resp.Body.Close()
	
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("subtitle processor error: %s", string(body))
	}
	
	var result map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("failed to decode response: %v", err)
	}
	
	jobID, ok := result["job_id"].(string)
	if !ok {
		return "", fmt.Errorf("invalid job_id in response")
	}
	
	// Poll for job completion
	for i := 0; i < 30; i++ { // Wait up to 30 seconds
		jobResp, err := http.Get(fmt.Sprintf("http://localhost:9002/jobs/%s", jobID))
		if err != nil {
			time.Sleep(1 * time.Second)
			continue
		}
		
		var jobResult map[string]interface{}
		if err := json.NewDecoder(jobResp.Body).Decode(&jobResult); err != nil {
			jobResp.Body.Close()
			time.Sleep(1 * time.Second)
			continue
		}
		jobResp.Body.Close()
		
		status, _ := jobResult["status"].(string)
		if status == "completed" {
			outputPath, _ := jobResult["output_path"].(string)
			return outputPath, nil
		} else if status == "failed" {
			errorMsg, _ := jobResult["error"].(string)
			return "", fmt.Errorf("subtitle processing failed: %s", errorMsg)
		}
		
		time.Sleep(1 * time.Second)
	}
	
	return "", fmt.Errorf("subtitle processing timeout")
}

func testVideoHandler(c *gin.Context) {
	var req TestVideoRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Call Video Generator service for test video
	testVideoReq := map[string]interface{}{
		"prompt":           req.SubtitleText,
		"test_info":        req.TestInfo,
		"background_color": req.BackgroundColor,
	}

	reqBody, _ := json.Marshal(testVideoReq)
	resp, err := http.Post("http://localhost:8003/generate-test-video", "application/json", bytes.NewBuffer(reqBody))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to call video generator: " + err.Error()})
		return
	}
	defer resp.Body.Close()

	var result map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to decode response: " + err.Error()})
		return
	}

	if resp.StatusCode != http.StatusOK {
		c.JSON(resp.StatusCode, gin.H{"error": "Video generator error: " + fmt.Sprintf("%v", result)})
		return
	}

	// Return the response from Video Generator
	c.JSON(http.StatusOK, gin.H{
		"message":      "Test video generation started",
		"job_id":       result["job_id"],
		"status":       result["status"],
		"download_url": fmt.Sprintf("http://localhost:8003/download/%s", result["job_id"]),
	})
}

// getImageDimensions uses FFprobe to get image dimensions
func getImageDimensions(imagePath string) (int, int, error) {
	cmd := exec.Command("ffprobe", 
		"-v", "quiet",
		"-print_format", "json",
		"-show_streams",
		imagePath)
	
	output, err := cmd.Output()
	if err != nil {
		return 0, 0, fmt.Errorf("ffprobe error: %v", err)
	}
	
	var result struct {
		Streams []struct {
			Width  int `json:"width"`
			Height int `json:"height"`
		} `json:"streams"`
	}
	
	if err := json.Unmarshal(output, &result); err != nil {
		return 0, 0, fmt.Errorf("failed to parse ffprobe output: %v", err)
	}
	
	if len(result.Streams) == 0 {
		return 0, 0, fmt.Errorf("no streams found in image")
	}
	
	return result.Streams[0].Width, result.Streams[0].Height, nil
}

func createTestTempDirs() {
	// Use paths relative to project root
	dirs := []string{"../../temp/test-videos", "../../temp/subtitled"}
	for _, dir := range dirs {
		os.MkdirAll(dir, 0755)
	}
}

func generateTestVideo(testInfo, backgroundColor, taskID string) (string, error) {
	// Set default background color if not provided
	if backgroundColor == "" {
		backgroundColor = "blue"
	}

	// Create test video with text overlay using FFmpeg
	// Use absolute path from project root
	videoPath := filepath.Join("..", "..", "temp", "test-videos", taskID+"_test_video.mp4")
	
	// Create a temporary text file to handle UTF-8 encoding properly
	testInfoFile := filepath.Join("..", "..", "temp", taskID+"_testinfo.txt")
	err := os.WriteFile(testInfoFile, []byte(testInfo), 0644)
	if err != nil {
		return "", fmt.Errorf("failed to create test info file: %v", err)
	}
	defer os.Remove(testInfoFile) // Clean up temporary file
	
	// Try multiple font paths for Chinese character support
	fontPaths := []string{
		"C:/Windows/Fonts/msjh.ttc",     // Microsoft JhengHei (Windows)
		"C:/Windows/Fonts/simhei.ttf",   // SimHei (Windows)
		"C:/Windows/Fonts/simsun.ttc",   // SimSun (Windows)
		"C:/Windows/Fonts/arial.ttf",    // Arial fallback
	}
	
	var fontPath string
	for _, path := range fontPaths {
		if _, err := os.Stat(path); err == nil {
			fontPath = path
			break
		}
	}
	
	if fontPath == "" {
		fontPath = "arial" // Use system default if no font file found
	}
	
	// Use textfile parameter to read UTF-8 encoded text from file
	drawTextFilter := fmt.Sprintf("drawtext=textfile='%s':fontcolor=white:fontsize=48:box=1:boxcolor=black@0.7:boxborderw=10:x=(w-text_w)/2:y=(h-text_h)/2:fontfile='%s'", testInfoFile, fontPath)
	
	// Create a solid color background with test info text
	cmd := exec.Command("ffmpeg",
		"-y", // overwrite output file
		"-f", "lavfi", // use libavfilter
		"-i", fmt.Sprintf("color=%s:size=1280x720:duration=5", backgroundColor),
		"-vf", drawTextFilter,
		"-t", "5", // 5 seconds duration
		"-pix_fmt", "yuv420p",
		"-r", "30", // 30 fps
		"-crf", "20", // constant rate factor for quality
		"-preset", "medium", // encoding preset
		videoPath)
	
	log.Printf("Executing FFmpeg test video command: %s", cmd.String())
	log.Printf("Test info: %s", testInfo)
	log.Printf("Using font: %s", fontPath)
	log.Printf("Test info file: %s", testInfoFile)
	
	// Execute command
	output, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("FFmpeg test video error: %v, output: %s", err, string(output))
	}
	
	log.Printf("Test video generated successfully: %s", videoPath)
	return videoPath, nil
}

type AddSubtitleRequest struct {
	ImagePath    string `json:"image_path" binding:"required"`
	SubtitleText string `json:"subtitle_text" binding:"required"`
	OutputPath   string `json:"output_path" binding:"required"`
}

// ExternalVideoRequest 處理外部完整API請求的結構體
type ExternalVideoRequest struct {
	ID               string `json:"id" binding:"required"`
	ImagePath        string `json:"image_path" binding:"required"`
	Prompt           string `json:"prompt" binding:"required"`
	Subtitle         string `json:"subtitle" binding:"required"`
	SubtitleColor    string `json:"subtitle_color"`
	SubtitlePosition string `json:"subtitle_position"`
	AspectRatio      string `json:"aspect_ratio"`
	ChineseFont      string `json:"chinese_font"`
	EnglishFont      string `json:"english_font"`
	TestMode         bool   `json:"test_mode"`
	ReturnURL        string `json:"return_url"`
}

// TaskStatus 任務狀態追蹤結構體
type TaskStatus struct {
	ID           string    `json:"id"`
	Status       string    `json:"status"`       // processing, video_generation, subtitle_processing, completed, failed
	Progress     int       `json:"progress"`     // 0-100
	CurrentStep  string    `json:"current_step"` // 當前處理步驟描述
	VideoJobID   string    `json:"video_job_id,omitempty"`
	SubtitleJobID string   `json:"subtitle_job_id,omitempty"`
	DownloadURL  string    `json:"download_url,omitempty"`
	ErrorMessage string    `json:"error_message,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// TaskStore 任務狀態存儲
type TaskStore struct {
	tasks sync.Map
	mu    sync.RWMutex
}

var taskStore = &TaskStore{}

// UpdateTaskStatus 更新任務狀態
func (ts *TaskStore) UpdateTaskStatus(taskID, status, currentStep string, progress int) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	
	if value, ok := ts.tasks.Load(taskID); ok {
		task := value.(*TaskStatus)
		task.Status = status
		task.CurrentStep = currentStep
		task.Progress = progress
		task.UpdatedAt = time.Now()
		ts.tasks.Store(taskID, task)
	}
}

// SetTaskError 設置任務錯誤
func (ts *TaskStore) SetTaskError(taskID, errorMessage string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	
	if value, ok := ts.tasks.Load(taskID); ok {
		task := value.(*TaskStatus)
		task.Status = "failed"
		task.ErrorMessage = errorMessage
		task.UpdatedAt = time.Now()
		ts.tasks.Store(taskID, task)
	}
}

// SetTaskCompleted 設置任務完成
func (ts *TaskStore) SetTaskCompleted(taskID, downloadURL string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	
	if value, ok := ts.tasks.Load(taskID); ok {
		task := value.(*TaskStatus)
		task.Status = "completed"
		task.Progress = 100
		task.CurrentStep = "任務完成"
		task.DownloadURL = downloadURL
		task.UpdatedAt = time.Now()
		ts.tasks.Store(taskID, task)
	}
}

// GetTaskStatus 獲取任務狀態
func (ts *TaskStore) GetTaskStatus(taskID string) (*TaskStatus, bool) {
	if value, ok := ts.tasks.Load(taskID); ok {
		return value.(*TaskStatus), true
	}
	return nil, false
}

// CreateTask 創建新任務
func (ts *TaskStore) CreateTask(taskID string) {
	task := &TaskStatus{
		ID:          taskID,
		Status:      "processing",
		Progress:    0,
		CurrentStep: "開始處理請求",
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}
	ts.tasks.Store(taskID, task)
}

func addSubtitleHandler(c *gin.Context) {
	var req AddSubtitleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// 調用 Subtitle Processor 服務的 create-video 端點
	subtitleReq := map[string]interface{}{
		"image_path":    req.ImagePath,
		"subtitle_text": req.SubtitleText,
		"position":      "bottom",
		"font_size":     24,
		"font_color":    "white",
		"duration":      5,
	}

	reqBody, _ := json.Marshal(subtitleReq)
	resp, err := http.Post("http://localhost:9002/create-video", "application/json", bytes.NewBuffer(reqBody))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to call subtitle processor: " + err.Error()})
		return
	}
	defer resp.Body.Close()

	var result map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to decode response: " + err.Error()})
		return
	}

	if resp.StatusCode != http.StatusAccepted {
		c.JSON(resp.StatusCode, gin.H{"error": "subtitle processor error: " + fmt.Sprintf("%v", result)})
		return
	}

	// 等待處理完成並返回結果
	jobID, ok := result["job_id"].(string)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Invalid job_id from subtitle processor"})
		return
	}

	// 輪詢任務狀態直到完成
	for i := 0; i < 30; i++ { // 最多等待30秒
		time.Sleep(1 * time.Second)
		
		jobResp, err := http.Get(fmt.Sprintf("http://localhost:9002/jobs/%s", jobID))
		if err != nil {
			continue
		}
		
		var jobResult map[string]interface{}
		if err := json.NewDecoder(jobResp.Body).Decode(&jobResult); err != nil {
			jobResp.Body.Close()
			continue
		}
		jobResp.Body.Close()
		
		status, _ := jobResult["status"].(string)
		if status == "completed" {
			c.JSON(http.StatusOK, gin.H{
				"message": "Subtitle processing completed",
				"job_id": jobID,
				"output_path": jobResult["output_path"],
			})
			return
		} else if status == "failed" {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Subtitle processing failed"})
			return
		}
	}
	
	c.JSON(http.StatusRequestTimeout, gin.H{"error": "Subtitle processing timeout"})
}

// externalVideoRequestHandler 處理外部完整API請求
func externalVideoRequestHandler(c *gin.Context) {
	// 讀取原始請求體進行調試
	body, _ := c.GetRawData()
	log.Printf("Raw request body: %s", string(body))
	
	// 重新設置請求體供後續解析
	c.Request.Body = io.NopCloser(bytes.NewBuffer(body))
	
	var req ExternalVideoRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	
	// 調試：打印解析後的字幕文本
	log.Printf("Parsed subtitle text: %s", req.Subtitle)

	// 設置默認值
	if req.SubtitleColor == "" {
		req.SubtitleColor = "#FFFFFF"
	}
	if req.SubtitlePosition == "" {
		req.SubtitlePosition = "bottom"
	}
	if req.AspectRatio == "" {
		req.AspectRatio = "16:9"
	}
	if req.ChineseFont == "" {
		req.ChineseFont = "Microsoft JhengHei"
	}
	if req.EnglishFont == "" {
		req.EnglishFont = "Arial"
	}

	// 創建任務狀態追蹤
	taskStore.CreateTask(req.ID)

	// 異步處理完整的影片生成流程
	go processExternalVideoRequest(req)

	c.JSON(http.StatusAccepted, gin.H{
		"message": "Request accepted",
		"task_id": req.ID,
		"status":  "processing",
	})
}

// getTaskStatusHandler 獲取任務狀態
func getTaskStatusHandler(c *gin.Context) {
	taskID := c.Param("id")
	if taskID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Task ID is required"})
		return
	}

	task, exists := taskStore.GetTaskStatus(taskID)
	if !exists {
		c.JSON(http.StatusNotFound, gin.H{"error": "Task not found"})
		return
	}

	c.JSON(http.StatusOK, task)
}

// processExternalVideoRequest 處理外部API請求的完整流程
func processExternalVideoRequest(req ExternalVideoRequest) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("Recovered from panic in processExternalVideoRequest for task %s: %v", req.ID, r)
			taskStore.SetTaskError(req.ID, fmt.Sprintf("系統錯誤: %v", r))
			if req.ReturnURL != "" {
				sendCallback(req.ReturnURL, req.ID, "failed", "")
			}
		}
	}()

	log.Printf("Starting external video request processing for task %s", req.ID)

	// 更新狀態：開始影片生成
	taskStore.UpdateTaskStatus(req.ID, "video_generation", "正在下載圖片", 5)

	// 步驟0: 下載圖片到本地（如果是外部URL）
	localImagePath, err := downloadImage(req.ImagePath, req.ID)
	if err != nil {
		log.Printf("Failed to download image for task %s: %v", req.ID, err)
		taskStore.SetTaskError(req.ID, fmt.Sprintf("圖片下載失敗: %v", err))
		if req.ReturnURL != "" {
			sendCallback(req.ReturnURL, req.ID, "failed", "")
		}
		return
	}

	// 更新狀態：開始影片生成
	taskStore.UpdateTaskStatus(req.ID, "video_generation", "正在生成影片", 10)

	// 步驟1: 調用Video Generator生成影片
	// 轉換為絕對路徑
	absImagePath, err := filepath.Abs(localImagePath)
	if err != nil {
		log.Printf("Failed to get absolute path for task %s: %v", req.ID, err)
		absImagePath = localImagePath // 如果轉換失敗，使用原路徑
	}
	log.Printf("Sending image path to Video Generator: %s", absImagePath)
	
	videoGenReq := map[string]interface{}{
		"image_path":   absImagePath,
		"prompt":       req.Prompt,
		"aspect_ratio": req.AspectRatio,
		"test_mode":    req.TestMode,
	}

	reqBody, _ := json.Marshal(videoGenReq)
	resp, err := http.Post("http://localhost:8003/generate-from-image", "application/json", bytes.NewBuffer(reqBody))
	if err != nil {
		log.Printf("Failed to call video generator for task %s: %v", req.ID, err)
		taskStore.SetTaskError(req.ID, fmt.Sprintf("影片生成服務調用失敗: %v", err))
		if req.ReturnURL != "" {
			sendCallback(req.ReturnURL, req.ID, "failed", "")
		}
		return
	}
	defer resp.Body.Close()

	var videoResult map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&videoResult); err != nil {
		log.Printf("Failed to decode video generator response for task %s: %v", req.ID, err)
		taskStore.SetTaskError(req.ID, fmt.Sprintf("影片生成服務響應解析失敗: %v", err))
		if req.ReturnURL != "" {
			sendCallback(req.ReturnURL, req.ID, "failed", "")
		}
		return
	}

	if resp.StatusCode != http.StatusOK {
		log.Printf("Video generator error for task %s: %v", req.ID, videoResult)
		taskStore.SetTaskError(req.ID, fmt.Sprintf("影片生成失敗: %v", videoResult))
		if req.ReturnURL != "" {
			sendCallback(req.ReturnURL, req.ID, "failed", "")
		}
		return
	}

	videoJobID, ok := videoResult["job_id"].(string)
	if !ok {
		log.Printf("Invalid job_id from video generator for task %s", req.ID)
		taskStore.SetTaskError(req.ID, "影片生成服務返回無效的任務ID")
		if req.ReturnURL != "" {
			sendCallback(req.ReturnURL, req.ID, "failed", "")
		}
		return
	}

	// 更新狀態：等待影片生成完成
	taskStore.UpdateTaskStatus(req.ID, "video_generation", "等待影片生成完成", 30)
	if value, ok := taskStore.tasks.Load(req.ID); ok {
		task := value.(*TaskStatus)
		task.VideoJobID = videoJobID
		taskStore.tasks.Store(req.ID, task)
	}

	// 等待影片生成完成
	videoPath, err := waitForVideoGeneration(videoJobID)
	if err != nil {
		log.Printf("Video generation failed for task %s: %v", req.ID, err)
		taskStore.SetTaskError(req.ID, fmt.Sprintf("影片生成失敗: %v", err))
		if req.ReturnURL != "" {
			sendCallback(req.ReturnURL, req.ID, "failed", "")
		}
		return
	}

	// 轉換為絕對路徑
	absoluteVideoPath := filepath.Join("C:\\Paul\\toDo\\genVideoSub_Go\\cmd\\video-generator", videoPath)
	log.Printf("Video path: %s, Absolute path: %s", videoPath, absoluteVideoPath)

	// 更新狀態：開始字幕處理
	taskStore.UpdateTaskStatus(req.ID, "subtitle_processing", "正在添加字幕", 60)

	// 步驟2: 調用Subtitle Processor添加字幕
	subtitleReq := map[string]interface{}{
		"video_url":         absoluteVideoPath,
		"subtitle_text":     req.Subtitle,
		"position":          req.SubtitlePosition,
		"font_color":        req.SubtitleColor,
		"chinese_font":      req.ChineseFont,
		"english_font":      req.EnglishFont,
		"font_size":         24,
	}

	subtitleReqBody, _ := json.Marshal(subtitleReq)
	subtitleResp, err := http.Post("http://localhost:9002/add-subtitle", "application/json", bytes.NewBuffer(subtitleReqBody))
	if err != nil {
		log.Printf("Failed to call subtitle processor for task %s: %v", req.ID, err)
		taskStore.SetTaskError(req.ID, fmt.Sprintf("字幕處理服務調用失敗: %v", err))
		if req.ReturnURL != "" {
			sendCallback(req.ReturnURL, req.ID, "failed", "")
		}
		return
	}
	defer subtitleResp.Body.Close()

	var subtitleResult map[string]interface{}
	if err := json.NewDecoder(subtitleResp.Body).Decode(&subtitleResult); err != nil {
		log.Printf("Failed to decode subtitle processor response for task %s: %v", req.ID, err)
		taskStore.SetTaskError(req.ID, fmt.Sprintf("字幕處理服務響應解析失敗: %v", err))
		if req.ReturnURL != "" {
			sendCallback(req.ReturnURL, req.ID, "failed", "")
		}
		return
	}

	if subtitleResp.StatusCode != http.StatusAccepted {
		log.Printf("Subtitle processor error for task %s: %v", req.ID, subtitleResult)
		taskStore.SetTaskError(req.ID, fmt.Sprintf("字幕處理失敗: %v", subtitleResult))
		if req.ReturnURL != "" {
			sendCallback(req.ReturnURL, req.ID, "failed", "")
		}
		return
	}

	subtitleJobID, ok := subtitleResult["job_id"].(string)
	if !ok {
		log.Printf("Invalid job_id from subtitle processor for task %s", req.ID)
		taskStore.SetTaskError(req.ID, "字幕處理服務返回無效的任務ID")
		if req.ReturnURL != "" {
			sendCallback(req.ReturnURL, req.ID, "failed", "")
		}
		return
	}

	// 更新狀態：等待字幕處理完成
	taskStore.UpdateTaskStatus(req.ID, "subtitle_processing", "等待字幕處理完成", 80)
	if value, ok := taskStore.tasks.Load(req.ID); ok {
		task := value.(*TaskStatus)
		task.SubtitleJobID = subtitleJobID
		taskStore.tasks.Store(req.ID, task)
	}

	// 等待字幕處理完成
	_, err = waitForSubtitleProcessing(subtitleJobID)
	if err != nil {
		log.Printf("Subtitle processing failed for task %s: %v", req.ID, err)
		taskStore.SetTaskError(req.ID, fmt.Sprintf("字幕處理失敗: %v", err))
		if req.ReturnURL != "" {
			sendCallback(req.ReturnURL, req.ID, "failed", "")
		}
		return
	}

	// 步驟3: 完成處理並發送回調
	log.Printf("External video request completed for task %s", req.ID)
	downloadURL := fmt.Sprintf("http://localhost:8000/api/v1/download/%s", req.ID)
	
	// 更新狀態：任務完成
	taskStore.SetTaskCompleted(req.ID, downloadURL)
	
	if req.ReturnURL != "" {
		sendCallback(req.ReturnURL, req.ID, "completed", downloadURL)
	}
}

// waitForVideoGeneration 等待影片生成完成
func waitForVideoGeneration(jobID string) (string, error) {
	for i := 0; i < 60; i++ { // 最多等待5分鐘
		time.Sleep(5 * time.Second)
		
		resp, err := http.Get(fmt.Sprintf("http://localhost:8003/jobs/%s", jobID))
		if err != nil {
			continue
		}
		
		var result map[string]interface{}
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
			resp.Body.Close()
			continue
		}
		resp.Body.Close()
		
		status, _ := result["status"].(string)
		if status == "completed" {
			if localPath, ok := result["local_path"].(string); ok {
				return localPath, nil
			}
		} else if status == "failed" {
			return "", fmt.Errorf("video generation failed")
		}
	}
	return "", fmt.Errorf("video generation timeout")
}

// waitForSubtitleProcessing 等待字幕處理完成
func waitForSubtitleProcessing(jobID string) (string, error) {
	for i := 0; i < 30; i++ { // 最多等待2.5分鐘
		time.Sleep(5 * time.Second)
		
		resp, err := http.Get(fmt.Sprintf("http://localhost:9002/jobs/%s", jobID))
		if err != nil {
			continue
		}
		
		var result map[string]interface{}
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
			resp.Body.Close()
			continue
		}
		resp.Body.Close()
		
		status, _ := result["status"].(string)
		if status == "completed" {
			if outputPath, ok := result["output_path"].(string); ok {
				return outputPath, nil
			}
		} else if status == "failed" {
			return "", fmt.Errorf("subtitle processing failed")
		}
	}
	return "", fmt.Errorf("subtitle processing timeout")
}

// sendCallback 發送回調通知
func sendCallback(returnURL, taskID, status, downloadURL string) {
	callbackData := map[string]interface{}{
		"task_id":     taskID,
		"status":      status,
		"download_url": downloadURL,
		"timestamp":   time.Now().Unix(),
	}

	reqBody, err := json.Marshal(callbackData)
	if err != nil {
		log.Printf("Failed to marshal callback data for task %s: %v", taskID, err)
		return
	}

	resp, err := http.Post(returnURL, "application/json", bytes.NewBuffer(reqBody))
	if err != nil {
		log.Printf("Failed to send callback for task %s: %v", taskID, err)
		return
	}
	defer resp.Body.Close()

	log.Printf("Callback sent successfully for task %s to %s", taskID, returnURL)
}