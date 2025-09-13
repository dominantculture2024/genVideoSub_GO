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
	"github.com/google/uuid"
)

type VideoJob struct {
	ID            string    `json:"id"`
	ExternalJobID string    `json:"external_job_id"`
	ImageURL      string    `json:"image_url"`
	Prompt        string    `json:"prompt"`
	Duration      int       `json:"duration"`
	TestMode      bool      `json:"test_mode"`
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
	r.POST("/generate-from-image", generateFromImageHandler)
	r.POST("/generate-test-video", generateTestVideoHandler)
	r.GET("/status/:jobId", getJobStatusHandler)
	r.GET("/jobs/:id", getJobHandler)
	r.GET("/download/:jobId", downloadVideoHandler)

	log.Println("Video Generator starting on :8003")
	log.Fatal(r.Run(":8003"))
}

func generateVideoHandler(c *gin.Context) {
	var req struct {
		ImageURL string `json:"image_url" binding:"required"`
		Prompt   string `json:"prompt" binding:"required"`
		Duration int    `json:"duration"`
		TestMode bool   `json:"test_mode"`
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
		TestMode:  req.TestMode,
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

// 新增：從圖片生成影片的端點（遷移自 API Gateway）
type SimpleVideoRequest struct {
	ImagePath string `json:"image_path" binding:"required"`
	Prompt    string `json:"prompt" binding:"required"`
}

type TestVideoRequest struct {
	TestInfo        string `json:"test_info" binding:"required"`
	SubtitleText    string `json:"subtitle_text"`
	BackgroundColor string `json:"background_color"`
}

// generateJobID 生成唯一的任務ID
func generateJobID() string {
	return uuid.New().String()
}

// generateFromImageHandler 處理從圖片生成影片的請求
func generateFromImageHandler(c *gin.Context) {
	var req struct {
		ImagePath   string `json:"image_path" binding:"required"`
		Prompt      string `json:"prompt" binding:"required"`
		AspectRatio string `json:"aspect_ratio"`
		TestMode    bool   `json:"test_mode"`
	}
	
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": "Invalid request format"})
		return
	}

	// 設置默認值 - 根據圖片尺寸自動判斷
	if req.AspectRatio == "" {
		// 嘗試獲取圖片尺寸來自動判斷比例
		if width, height, err := getImageDimensionsFromURL(req.ImagePath); err == nil {
			if height > width {
				req.AspectRatio = "9:16" // 豎圖使用豎屏比例
			} else if width > height {
				req.AspectRatio = "16:9" // 橫圖使用橫屏比例
			} else {
				req.AspectRatio = "1:1" // 正方形圖片使用1:1比例
			}
			log.Printf("Auto-detected aspect ratio %s for image %dx%d", req.AspectRatio, width, height)
		} else {
			req.AspectRatio = "16:9" // 默認橫屏
			log.Printf("Failed to detect image dimensions, using default 16:9: %v", err)
		}
	}

	// 創建新的任務
	jobID := generateJobID()
	job := &VideoJob{
		ID:          jobID,
		Prompt:      req.Prompt,
		TestMode:    req.TestMode,
		Status:      "pending",
		CreatedAt:   time.Now(),
		ExpiresAt:   time.Now().Add(24 * time.Hour),
		APIResponse: map[string]interface{}{
			"image_path":   req.ImagePath,
			"aspect_ratio": req.AspectRatio,
		},
	}

	store.jobs.Store(jobID, job)

	// 異步處理影片生成
	go processImageToVideoGeneration(job)

	c.JSON(200, gin.H{
		"job_id": jobID,
		"status": "pending",
		"message": "Video generation started",
		"aspect_ratio": req.AspectRatio,
	})
}

// generateTestVideoHandler 處理測試影片生成的請求
func generateTestVideoHandler(c *gin.Context) {
	var req TestVideoRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": "Invalid request format"})
		return
	}

	// 創建新的任務
	jobID := generateJobID()
	job := &VideoJob{
		ID:        jobID,
		Prompt:    req.TestInfo,
		Status:    "pending",
		CreatedAt: time.Now(),
		ExpiresAt: time.Now().Add(24 * time.Hour),
		APIResponse: map[string]interface{}{
			"background_color": req.BackgroundColor,
			"subtitle_text":    req.SubtitleText,
		},
	}

	store.jobs.Store(jobID, job)

	// 異步處理測試影片生成
	go processTestVideoGeneration(job)

	c.JSON(200, gin.H{
		"job_id": jobID,
		"status": "pending",
		"message": "Test video generation started",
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

func downloadVideoHandler(c *gin.Context) {
	jobId := c.Param("jobId")
	value, exists := store.jobs.Load(jobId)
	if !exists {
		c.JSON(http.StatusNotFound, gin.H{"error": "Job not found"})
		return
	}

	job := value.(*VideoJob)
	if job.Status != "completed" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Video not ready yet"})
		return
	}

	if job.LocalPath == "" {
		c.JSON(http.StatusNotFound, gin.H{"error": "Video file not found"})
		return
	}

	// 檢查文件是否存在
	if _, err := os.Stat(job.LocalPath); os.IsNotExist(err) {
		c.JSON(http.StatusNotFound, gin.H{"error": "Video file not found on disk"})
		return
	}

	// 設置響應頭
	c.Header("Content-Description", "File Transfer")
	c.Header("Content-Transfer-Encoding", "binary")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%s.mp4", jobId))
	c.Header("Content-Type", "video/mp4")

	// 發送文件
	c.File(job.LocalPath)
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

	if job.TestMode {
		// 測試模式：直接將圖片轉換為5秒定鏡頭影片
		if err := generateTestModeVideo(job); err != nil {
			job.Status = "failed"
			store.jobs.Store(job.ID, job)
			log.Printf("Test mode video generation failed for job %s: %v", job.ID, err)
			return
		}
	} else {
		// 正常模式：調用外部API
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

// generateTestModeVideo 在測試模式下直接將圖片轉換為5秒定鏡頭影片
func generateTestModeVideo(job *VideoJob) error {
	log.Printf("Starting test mode video generation for job %s", job.ID)

	// 下載或獲取圖片
	imagePath, err := downloadImageForTestMode(job.ImageURL, job.ID)
	if err != nil {
		return fmt.Errorf("failed to download image: %v", err)
	}

	// 使用FFmpeg將圖片轉換為影片
	videoPath, err := convertImageToVideo(imagePath, job.ID, job.Duration)
	if err != nil {
		return fmt.Errorf("failed to convert image to video: %v", err)
	}

	job.LocalPath = videoPath
	job.ResultURL = fmt.Sprintf("http://localhost:8003/download/%s", job.ID)
	log.Printf("Test mode video generated successfully: %s", videoPath)

	return nil
}

// downloadImageForTestMode 下載圖片到本地
func downloadImageForTestMode(imageURL, jobID string) (string, error) {
	// 檢查是否為本地文件路徑
	if strings.HasPrefix(imageURL, "file://") || filepath.IsAbs(imageURL) {
		// 本地文件路徑（絕對路徑或file://協議）
		localPath := strings.TrimPrefix(imageURL, "file://")
		if _, err := os.Stat(localPath); err != nil {
			return "", fmt.Errorf("local image file does not exist: %s", localPath)
		}
		return localPath, nil
	}
	
	// 檢查是否為相對路徑（不包含協議且不是絕對路徑）
	if !strings.Contains(imageURL, "://") {
		// 相對路徑，從項目根目錄開始查找
		wd, _ := os.Getwd()
		// 從 cmd/video-generator 回到項目根目錄
		projectRoot := filepath.Dir(filepath.Dir(wd))
		localPath := filepath.Join(projectRoot, imageURL)
		
		if _, err := os.Stat(localPath); err != nil {
			return "", fmt.Errorf("local image file does not exist: %s", localPath)
		}
		return localPath, nil
	}

	// 網路URL，需要下載
	resp, err := http.Get(imageURL)
	if err != nil {
		return "", fmt.Errorf("failed to download image: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("bad status: %s", resp.Status)
	}

	// 創建本地文件
	imagePath := filepath.Join("./temp/images", jobID+"_image.jpg")
	os.MkdirAll("./temp/images", 0755)

	out, err := os.Create(imagePath)
	if err != nil {
		return "", fmt.Errorf("failed to create image file: %v", err)
	}
	defer out.Close()

	_, err = io.Copy(out, resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to save image: %v", err)
	}

	return imagePath, nil
}

// convertImageToVideo 使用FFmpeg將圖片轉換為影片
func convertImageToVideo(imagePath, jobID string, duration int) (string, error) {
	return convertImageToVideoWithAspectRatio(imagePath, jobID, duration, "16:9")
}

// convertImageToVideoWithAspectRatio 使用FFmpeg將圖片轉換為指定比例的影片
func convertImageToVideoWithAspectRatio(imagePath, jobID string, duration int, aspectRatio string) (string, error) {
	videoPath := filepath.Join("./temp/videos", jobID+".mp4")

	// 獲取圖片尺寸
	width, height, err := getImageDimensions(imagePath)
	if err != nil {
		return "", fmt.Errorf("failed to get image dimensions: %v", err)
	}

	log.Printf("Original image dimensions: %dx%d", width, height)

	// 根據aspect_ratio計算目標尺寸
	targetWidth, targetHeight := calculateTargetDimensions(width, height, aspectRatio)

	// 確保尺寸為偶數（H.264編碼要求）
	if targetWidth%2 != 0 {
		targetWidth--
	}
	if targetHeight%2 != 0 {
		targetHeight--
	}

	log.Printf("Target video dimensions for %s: %dx%d", aspectRatio, targetWidth, targetHeight)

	// FFmpeg命令：將圖片轉換為影片，調整尺寸並保持長寬比
	scaleFilter := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:black", targetWidth, targetHeight, targetWidth, targetHeight)
	cmd := exec.Command("ffmpeg",
		"-y", // 覆蓋輸出文件
		"-loop", "1",
		"-i", imagePath,
		"-t", fmt.Sprintf("%d", duration), // 影片長度
		"-vf", scaleFilter, // 調整尺寸並添加黑邊
		"-pix_fmt", "yuv420p",
		"-r", "30", // 30 fps
		"-crf", "20", // 品質設定
		"-preset", "medium", // 編碼預設
		videoPath)

	log.Printf("Executing FFmpeg command: %s", cmd.String())

	// 執行命令
	output, err := cmd.CombinedOutput()
	if err != nil {
		log.Printf("FFmpeg command failed: %v", err)
		log.Printf("FFmpeg output: %s", string(output))
		return "", fmt.Errorf("FFmpeg error: %v, output: %s", err, string(output))
	}

	log.Printf("Video generated successfully: %s", videoPath)
	return videoPath, nil
}

// calculateTargetDimensions 根據aspect_ratio計算目標尺寸
func calculateTargetDimensions(originalWidth, originalHeight int, aspectRatio string) (int, int) {
	switch aspectRatio {
	case "9:16":
		// 豎屏比例
		if originalWidth > originalHeight {
			// 橫圖轉豎屏
			return 720, 1280
		} else {
			// 豎圖保持豎屏
			return 720, 1280
		}
	case "1:1":
		return 720, 720 // 正方形
	case "16:9":
		fallthrough
	default:
		// 橫屏比例（默認）
		return 1280, 720
	}
}

// getImageDimensions 使用FFprobe獲取圖片尺寸
func getImageDimensions(imagePath string) (int, int, error) {
	log.Printf("Getting image dimensions for: %s", imagePath)
	
	// 檢查文件是否存在
	if _, err := os.Stat(imagePath); os.IsNotExist(err) {
		log.Printf("Image file does not exist: %s", imagePath)
		return 0, 0, fmt.Errorf("image file does not exist: %s", imagePath)
	}
	
	cmd := exec.Command("ffprobe",
		"-v", "quiet",
		"-print_format", "json",
		"-show_streams",
		imagePath)

	log.Printf("Executing ffprobe command: %s", cmd.String())
	output, err := cmd.CombinedOutput()
	if err != nil {
		log.Printf("ffprobe command failed: %v", err)
		log.Printf("ffprobe output: %s", string(output))
		return 0, 0, fmt.Errorf("ffprobe error: %v, output: %s", err, string(output))
	}
	
	log.Printf("ffprobe output: %s", string(output))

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

// processTestVideoGeneration 處理測試影片生成（遷移自 API Gateway）
func processTestVideoGeneration(job *VideoJob) {
	defer func() {
		if r := recover(); r != nil {
			job.Status = "failed"
			store.jobs.Store(job.ID, job)
			log.Printf("Test video generation failed for job %s: %v", job.ID, r)
		}
	}()

	job.Status = "processing"
	store.jobs.Store(job.ID, job)

	// 從 APIResponse 中獲取額外信息
	subtitleText := ""
	backgroundColor := "blue"
	if job.APIResponse != nil {
		if st, ok := job.APIResponse["subtitle_text"].(string); ok {
			subtitleText = st
		}
		if bc, ok := job.APIResponse["background_color"].(string); ok {
			backgroundColor = bc
		}
	}

	// 生成測試影片
	videoPath, err := generateTestVideoWithText(job.Prompt, backgroundColor, job.ID)
	if err != nil {
		job.Status = "failed"
		store.jobs.Store(job.ID, job)
		log.Printf("Test video generation failed for job %s: %v", job.ID, err)
		return
	}

	// 如果有字幕文本，添加字幕
	if subtitleText != "" {
		subtitledPath, err := addSubtitleToVideo(videoPath, subtitleText, job.ID)
		if err != nil {
			log.Printf("Failed to add subtitle for job %s: %v", job.ID, err)
			// 即使字幕添加失敗，也使用原始影片
		} else {
			videoPath = subtitledPath
		}
	}

	job.LocalPath = videoPath
	job.ResultURL = fmt.Sprintf("http://localhost:8003/download/%s", job.ID)
	job.Status = "completed"
	store.jobs.Store(job.ID, job)

	log.Printf("Test video generation completed for job %s: %s", job.ID, videoPath)
}

// generateTestVideoWithText 生成帶文字的測試影片（遷移自 API Gateway）
func generateTestVideoWithText(testInfo, backgroundColor, taskID string) (string, error) {
	// 設置默認背景顏色
	if backgroundColor == "" {
		backgroundColor = "blue"
	}

	// 創建測試影片路徑
	videoPath := filepath.Join("./temp/videos", taskID+"_test_video.mp4")
	
	// 創建臨時文字文件以處理 UTF-8 編碼
	testInfoFile := filepath.Join("./temp", taskID+"_testinfo.txt")
	err := os.WriteFile(testInfoFile, []byte(testInfo), 0644)
	if err != nil {
		return "", fmt.Errorf("failed to create test info file: %v", err)
	}
	defer os.Remove(testInfoFile) // 清理臨時文件
	
	// 嘗試多個字體路徑以支持中文字符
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
		fontPath = "arial" // 使用系統默認字體
	}
	
	// 使用 textfile 參數從文件讀取 UTF-8 編碼的文字
	drawTextFilter := fmt.Sprintf("drawtext=textfile='%s':fontcolor=white:fontsize=48:box=1:boxcolor=black@0.7:boxborderw=10:x=(w-text_w)/2:y=(h-text_h)/2:fontfile='%s'", testInfoFile, fontPath)
	
	// 創建帶有測試信息文字的純色背景
	cmd := exec.Command("ffmpeg",
		"-y", // 覆蓋輸出文件
		"-f", "lavfi", // 使用 libavfilter
		"-i", fmt.Sprintf("color=%s:size=1280x720:duration=5", backgroundColor),
		"-vf", drawTextFilter,
		"-t", "5", // 5秒長度
		"-pix_fmt", "yuv420p",
		"-r", "30", // 30 fps
		"-crf", "20", // 品質設定
		"-preset", "medium", // 編碼預設
		videoPath)
	
	log.Printf("Executing FFmpeg test video command: %s", cmd.String())
	log.Printf("Test info: %s", testInfo)
	log.Printf("Using font: %s", fontPath)
	log.Printf("Test info file: %s", testInfoFile)
	
	// 執行命令
	output, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("FFmpeg test video error: %v, output: %s", err, string(output))
	}
	
	log.Printf("Test video generated successfully: %s", videoPath)
	return videoPath, nil
}

// addSubtitleToVideo 為影片添加字幕
func addSubtitleToVideo(videoPath, subtitleText, taskID string) (string, error) {
	subtitledPath := filepath.Join("./temp/videos", taskID+"_subtitled.mp4")
	
	// 創建臨時字幕文件
	subtitleFile := filepath.Join("./temp", taskID+"_subtitle.txt")
	err := os.WriteFile(subtitleFile, []byte(subtitleText), 0644)
	if err != nil {
		return "", fmt.Errorf("failed to create subtitle file: %v", err)
	}
	defer os.Remove(subtitleFile)
	
	// 字體路徑
	fontPaths := []string{
		"C:/Windows/Fonts/msjh.ttc",
		"C:/Windows/Fonts/simhei.ttf",
		"C:/Windows/Fonts/simsun.ttc",
		"C:/Windows/Fonts/arial.ttf",
	}
	
	var fontPath string
	for _, path := range fontPaths {
		if _, err := os.Stat(path); err == nil {
			fontPath = path
			break
		}
	}
	
	if fontPath == "" {
		fontPath = "arial"
	}
	
	// 添加字幕的 FFmpeg 命令
	drawTextFilter := fmt.Sprintf("drawtext=textfile='%s':fontcolor=white:fontsize=24:box=1:boxcolor=black@0.7:boxborderw=5:x=(w-text_w)/2:y=h-text_h-50:fontfile='%s'", subtitleFile, fontPath)
	
	cmd := exec.Command("ffmpeg",
		"-y",
		"-i", videoPath,
		"-vf", drawTextFilter,
		"-c:a", "copy", // 複製音頻（如果有）
		subtitledPath)
	
	log.Printf("Adding subtitle to video: %s", cmd.String())
	
	output, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("FFmpeg subtitle error: %v, output: %s", err, string(output))
	}
	
	log.Printf("Subtitle added successfully: %s", subtitledPath)
	return subtitledPath, nil
}

// processImageToVideoGeneration 處理從圖片生成影片（遷移自 API Gateway）
func processImageToVideoGeneration(job *VideoJob) {
	defer func() {
		if r := recover(); r != nil {
			job.Status = "failed"
			store.jobs.Store(job.ID, job)
			log.Printf("Image to video generation failed for job %s: %v", job.ID, r)
		}
	}()

	job.Status = "processing"
	store.jobs.Store(job.ID, job)

	// 從 APIResponse 中獲取圖片路徑和aspect_ratio
	imagePath := ""
	aspectRatio := "16:9" // 默認值
	if job.APIResponse != nil {
		if ip, ok := job.APIResponse["image_path"].(string); ok {
			imagePath = ip
		}
		if ar, ok := job.APIResponse["aspect_ratio"].(string); ok {
			aspectRatio = ar
		}
	}

	if imagePath == "" {
		job.Status = "failed"
		store.jobs.Store(job.ID, job)
		log.Printf("Image path not provided for job %s", job.ID)
		return
	}

	// 生成影片
	videoPath, err := generateVideoFromImageWithAspectRatio(imagePath, job.ID, aspectRatio)
	if err != nil {
		job.Status = "failed"
		store.jobs.Store(job.ID, job)
		log.Printf("Image to video generation failed for job %s: %v", job.ID, err)
		return
	}

	job.LocalPath = videoPath
	job.ResultURL = fmt.Sprintf("http://localhost:8003/download/%s", job.ID)
	job.Status = "completed"
	store.jobs.Store(job.ID, job)

	log.Printf("Image to video generation completed for job %s: %s", job.ID, videoPath)
}

// generateVideoFromImage 從圖片生成影片（遷移自 API Gateway）
func generateVideoFromImage(imagePath, taskID string) (string, error) {
	return generateVideoFromImageWithAspectRatio(imagePath, taskID, "16:9")
}

// generateVideoFromImageWithAspectRatio 從圖片生成指定比例的影片並加入zoom in效果
func generateVideoFromImageWithAspectRatio(imagePath, taskID, aspectRatio string) (string, error) {
	// 獲取圖片尺寸
	width, height, err := getImageDimensionsFromURL(imagePath)
	if err != nil {
		return "", fmt.Errorf("failed to get image dimensions: %v", err)
	}

	originalAspectRatio := float64(width) / float64(height)
	log.Printf("Original image aspect ratio: %.3f (%dx%d)", originalAspectRatio, width, height)
	log.Printf("Target aspect ratio: %s", aspectRatio)

	// 根據指定的aspect_ratio計算目標尺寸
	var targetWidth, targetHeight int
	switch aspectRatio {
	case "9:16":
		// 豎屏比例 - 720x1280
		targetWidth = 720
		targetHeight = 1280
	case "1:1":
		// 正方形比例 - 720x720
		targetWidth = 720
		targetHeight = 720
	case "16:9":
		fallthrough
	default:
		// 橫屏比例 - 1280x720
		targetWidth = 1280
		targetHeight = 720
	}

	// 創建輸出影片路徑
	videoPath := filepath.Join("./temp/videos", taskID+"_generated.mp4")

	// 創建視頻濾鏡：先縮放並保持比例，然後添加黑邊，最後加入zoom效果
	// 1. scale: 縮放圖片以適應目標尺寸，保持原始比例
	// 2. pad: 添加黑邊以達到精確的目標尺寸
	// 3. zoompan: 添加平滑的zoom in效果
	scaleFilter := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease", targetWidth, targetHeight)
	padFilter := fmt.Sprintf("pad=%d:%d:(ow-iw)/2:(oh-ih)/2:black", targetWidth, targetHeight)
	zoomFilter := fmt.Sprintf("zoompan=z='min(zoom+0.0001,1.05)':d=150:x=iw/2-(iw/zoom/2):y=ih/2-(ih/zoom/2):s=%dx%d", targetWidth, targetHeight)
	videoFilter := fmt.Sprintf("%s,%s,%s", scaleFilter, padFilter, zoomFilter)

	// 使用 FFmpeg 將圖片轉換為 5 秒影片
	cmd := exec.Command("ffmpeg",
		"-y", // 覆蓋輸出文件
		"-loop", "1", // 循環輸入圖片
		"-i", imagePath, // 輸入圖片
		"-t", "5", // 5秒長度
		"-vf", videoFilter, // 視頻濾鏡
		"-pix_fmt", "yuv420p", // 像素格式
		"-r", "30", // 30 fps
		"-crf", "20", // 品質設定
		"-preset", "medium", // 編碼預設
		videoPath)

	log.Printf("Executing FFmpeg image to video command: %s", cmd.String())
	log.Printf("Image dimensions: %dx%d, Target: %dx%d (aspect ratio: %.3f)", width, height, targetWidth, targetHeight, originalAspectRatio)

	// 執行命令
	output, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("FFmpeg image to video error: %v, output: %s", err, string(output))
	}

	log.Printf("Video with zoom effect generated successfully from image: %s", videoPath)
	return videoPath, nil
}

// getImageDimensionsFFprobe 使用 FFprobe 獲取圖片尺寸（遷移自 API Gateway）
func getImageDimensionsFFprobe(imagePath string) (int, int, error) {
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

	err = json.Unmarshal(output, &result)
	if err != nil {
		return 0, 0, fmt.Errorf("failed to parse ffprobe output: %v", err)
	}

	if len(result.Streams) == 0 {
		return 0, 0, fmt.Errorf("no streams found in image")
	}

	return result.Streams[0].Width, result.Streams[0].Height, nil
}

// getImageDimensionsFromURL 從URL獲取圖片尺寸
func getImageDimensionsFromURL(imageURL string) (int, int, error) {
	// 如果是本地文件路徑，直接使用FFprobe
	if !strings.HasPrefix(imageURL, "http://") && !strings.HasPrefix(imageURL, "https://") {
		return getImageDimensionsFFprobe(imageURL)
	}

	// 對於URL，使用FFprobe直接處理
	cmd := exec.Command("ffprobe",
		"-v", "quiet",
		"-print_format", "json",
		"-show_streams",
		imageURL)

	output, err := cmd.Output()
	if err != nil {
		return 0, 0, fmt.Errorf("ffprobe error for URL %s: %v", imageURL, err)
	}

	var result struct {
		Streams []struct {
			Width  int `json:"width"`
			Height int `json:"height"`
		} `json:"streams"`
	}

	err = json.Unmarshal(output, &result)
	if err != nil {
		return 0, 0, fmt.Errorf("failed to parse ffprobe output: %v", err)
	}

	if len(result.Streams) == 0 {
		return 0, 0, fmt.Errorf("no streams found in image")
	}

	return result.Streams[0].Width, result.Streams[0].Height, nil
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