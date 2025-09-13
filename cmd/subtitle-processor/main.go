package main

import (
	"encoding/json"
	"fmt"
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

type SubtitleJob struct {
	ID           string    `json:"id"`
	VideoURL     string    `json:"video_url"`
	SubtitleText string    `json:"subtitle_text"`
	Position     string    `json:"position"`
	FontSize     int       `json:"font_size"`
	FontColor    string    `json:"font_color"`
	ChineseFont  string    `json:"chinese_font"`
	EnglishFont  string    `json:"english_font"`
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

	// 從環境變量讀取端口，默認為8004
	port := os.Getenv("PORT")
	if port == "" {
		port = "8004"
	}
	port = ":" + port

	log.Printf("Subtitle Processor starting on %s", port)
	log.Fatal(r.Run(port))
}

func addSubtitleHandler(c *gin.Context) {
	var req struct {
		VideoURL     string `json:"video_url" binding:"required"`
		SubtitleText string `json:"subtitle_text" binding:"required"`
		Position     string `json:"position"`
		FontSize     int    `json:"font_size"`
		FontColor    string `json:"font_color"`
		ChineseFont  string `json:"chinese_font"`
		EnglishFont  string `json:"english_font"`
	}

	// 確保請求和響應內容類型為UTF-8
	c.Header("Content-Type", "application/json; charset=utf-8")
	
	// 讀取原始請求體以確保UTF-8編碼正確處理
	body, err := c.GetRawData()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Failed to read request body"})
		return
	}
	
	// 手動解析JSON以確保UTF-8編碼
	if err := json.Unmarshal(body, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	
	// 記錄接收到的中文字幕文本以進行調試
	log.Printf("Received subtitle text: %s (length: %d)", req.SubtitleText, len(req.SubtitleText))
	log.Printf("Subtitle text bytes: %v", []byte(req.SubtitleText))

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
	if req.ChineseFont == "" {
		req.ChineseFont = "Microsoft JhengHei"
	}
	if req.EnglishFont == "" {
		req.EnglishFont = "Arial"
	}

	job := &SubtitleJob{
		ID:           uuid.New().String(),
		VideoURL:     req.VideoURL,
		SubtitleText: req.SubtitleText,
		Position:     req.Position,
		FontSize:     req.FontSize,
		FontColor:    req.FontColor,
		ChineseFont:  req.ChineseFont,
		EnglishFont:  req.EnglishFont,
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
		ChineseFont  string `json:"chinese_font"`
		EnglishFont  string `json:"english_font"`
		Duration     int    `json:"duration"`
		AspectRatio  string `json:"aspect_ratio"`
	}

	// 確保請求和響應內容類型為UTF-8
	c.Header("Content-Type", "application/json; charset=utf-8")
	
	// 讀取原始請求體以確保UTF-8編碼正確處理
	body, err := c.GetRawData()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Failed to read request body"})
		return
	}
	
	// 手動解析JSON以確保UTF-8編碼
	if err := json.Unmarshal(body, &req); err != nil {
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
	if req.ChineseFont == "" {
		req.ChineseFont = "Microsoft JhengHei"
	}
	if req.EnglishFont == "" {
		req.EnglishFont = "Arial"
	}
	if req.Duration == 0 {
		req.Duration = 5
	}

	// 設置默認aspect_ratio - 根據圖片尺寸自動判斷
	if req.AspectRatio == "" {
		// 嘗試獲取圖片尺寸來自動判斷比例
		if width, height, err := getImageDimensions(req.ImagePath); err == nil {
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

	job := &SubtitleJob{
		ID:           uuid.New().String(),
		VideoURL:     req.ImagePath, // 重用字段存儲圖片路徑
		SubtitleText: req.SubtitleText,
		Position:     req.Position,
		FontSize:     req.FontSize,
		FontColor:    req.FontColor,
		ChineseFont:  req.ChineseFont,
		EnglishFont:  req.EnglishFont,
		Status:       "processing",
		CreatedAt:    time.Now(),
		ExpiresAt:    time.Now().Add(30 * time.Minute),
	}

	store.jobs.Store(job.ID, job)

	// 異步處理影片創建
	go processVideoCreation(job, req.Duration, req.AspectRatio)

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
	
	// 確保響應內容類型為UTF-8
	c.Header("Content-Type", "application/json; charset=utf-8")
	
	// 記錄返回的中文字幕文本以進行調試
	log.Printf("Returning job %s with subtitle text: %s (length: %d)", job.ID, job.SubtitleText, len(job.SubtitleText))
	log.Printf("Subtitle text bytes: %v", []byte(job.SubtitleText))
	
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

	if err := addSubtitleWithFFmpegAdvanced(job.VideoURL, job.SubtitleText, job.Position, job.FontSize, job.FontColor, job.ChineseFont, job.EnglishFont, outputPath); err != nil {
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

func processVideoCreation(job *SubtitleJob, duration int, aspectRatio string) {
	defer func() {
		if r := recover(); r != nil {
			job.Status = "failed"
			store.jobs.Store(job.ID, job)
			log.Printf("Video creation failed for job %s: %v", job.ID, r)
		}
	}()

	// 模擬從圖片創建影片並添加字幕
	outputPath := filepath.Join("./temp/subtitled", fmt.Sprintf("%s_video.mp4", job.ID))

	// 創建帶字幕的影片
	err := createVideoFromImageWithSubtitleAdvanced(job.VideoURL, job.SubtitleText, job.Position, job.FontSize, job.FontColor, job.ChineseFont, job.EnglishFont, duration, aspectRatio, outputPath)
	if err != nil {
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
	return addSubtitleWithFFmpegAdvanced(videoPath, subtitleText, position, fontSize, fontColor, "Microsoft JhengHei", "Arial", outputPath)
}

func addSubtitleWithFFmpegAdvanced(videoPath, subtitleText, position string, fontSize int, fontColor, chineseFont, englishFont, outputPath string) error {
	// Try different font paths based on font names
	fontPaths := []string{
		"C:/Windows/Fonts/msjh.ttc",     // Microsoft JhengHei (Windows) - Primary Chinese font
		"C:/Windows/Fonts/simsun.ttc",   // SimSun (Windows) - Secondary Chinese font
		"C:/Windows/Fonts/simhei.ttf",   // SimHei (Windows) - Tertiary Chinese font
		fmt.Sprintf("C:/Windows/Fonts/%s.ttc", strings.ReplaceAll(strings.ToLower(chineseFont), " ", "")),
		fmt.Sprintf("C:/Windows/Fonts/%s.ttf", strings.ReplaceAll(strings.ToLower(chineseFont), " ", "")),
		"C:/Windows/Fonts/arial.ttf",    // Arial fallback
	}
	
	var fontPath string
	for _, path := range fontPaths {
		if _, err := os.Stat(path); err == nil {
			fontPath = path
			break
		}
	}
	
	// Create a temporary text file with UTF-8 encoding for Chinese text
	textFile := filepath.Join("temp", fmt.Sprintf("%s_text.txt", filepath.Base(outputPath)))
	os.MkdirAll("temp", 0755)
	
	// 確保字幕文本正確編碼並記錄調試信息
	log.Printf("Writing subtitle text to file: %s", subtitleText)
	log.Printf("Subtitle text length: %d, bytes: %v", len(subtitleText), []byte(subtitleText))
	
	// Write subtitle text to file with UTF-8 encoding (without BOM)
	textBytes := []byte(subtitleText)
	if err := os.WriteFile(textFile, textBytes, 0644); err != nil {
		return fmt.Errorf("failed to create text file: %v", err)
	}
	
	// 驗證文件內容
	if readBack, err := os.ReadFile(textFile); err == nil {
		log.Printf("File content verification: %s (bytes: %v)", string(readBack), readBack)
	} else {
		log.Printf("Failed to verify file content: %v", err)
	}
	
	defer os.Remove(textFile) // Clean up temporary file
	
	// Use drawtext filter with textfile parameter for better UTF-8 support
	var subtitlesFilter string
	if fontPath != "" {
		fontPathForFFmpeg := strings.ReplaceAll(fontPath, "\\", "/")
		fontPathEscaped := strings.ReplaceAll(fontPathForFFmpeg, ":", "\\:")
		textFileForFFmpeg := strings.ReplaceAll(textFile, "\\", "/")
		textFileEscaped := strings.ReplaceAll(textFileForFFmpeg, ":", "\\:")
		subtitlesFilter = fmt.Sprintf("drawtext=fontfile='%s':textfile='%s':fontcolor=white:fontsize=32:x=(w-text_w)/2:y=h-text_h-50:borderw=2:bordercolor=black", fontPathEscaped, textFileEscaped)
		log.Printf("Using drawtext with font file: %s and text file: %s", fontPathForFFmpeg, textFileForFFmpeg)
	} else {
		textFileForFFmpeg := strings.ReplaceAll(textFile, "\\", "/")
		textFileEscaped := strings.ReplaceAll(textFileForFFmpeg, ":", "\\:")
		subtitlesFilter = fmt.Sprintf("drawtext=fontfile='C:/Windows/Fonts/msjh.ttc':textfile='%s':fontcolor=white:fontsize=32:x=(w-text_w)/2:y=h-text_h-50:borderw=2:bordercolor=black", textFileEscaped)
		log.Printf("Using drawtext with system font and text file: %s", textFileForFFmpeg)
	}
	
	cmd := exec.Command("ffmpeg",
		"-y", // overwrite output file
		"-i", videoPath,
		"-vf", subtitlesFilter,
		"-c:v", "libx264", // video codec
		"-crf", "20", // constant rate factor
		"-preset", "medium", // encoding preset
		"-pix_fmt", "yuv420p", // pixel format for compatibility
		"-c:a", "copy", // copy audio stream if exists
		outputPath)
	
	log.Printf("Executing FFmpeg subtitle command: %s", cmd.String())
	log.Printf("Original subtitle text: %s", subtitleText)
	if fontPath != "" {
		log.Printf("Using font file: %s", fontPath)
	} else {
		log.Printf("Warning: No suitable font file found, using system default")
	}
	
	// Execute command
	output, err := cmd.CombinedOutput()
	if err != nil {
		log.Printf("FFmpeg subtitle command failed: %v", err)
		log.Printf("FFmpeg subtitle output: %s", string(output))
		return fmt.Errorf("FFmpeg subtitle error: %v, output: %s", err, string(output))
	}
	
	log.Printf("Subtitled video generated successfully: %s", outputPath)
	return nil
}

func createVideoFromImageWithSubtitle(imagePath, subtitleText, position string, fontSize int, fontColor string, duration int, outputPath string) error {
	return createVideoFromImageWithSubtitleAdvanced(imagePath, subtitleText, position, fontSize, fontColor, "Microsoft JhengHei", "Arial", duration, "16:9", outputPath)
}

func createVideoFromImageWithSubtitleAdvanced(imagePath, subtitleText, position string, fontSize int, fontColor, chineseFont, englishFont string, duration int, aspectRatio, outputPath string) error {
	// Step 1: Create video from image
	tempVideoPath := filepath.Join("temp", fmt.Sprintf("%s_temp_video.mp4", filepath.Base(outputPath)))
	
	// Get image dimensions first
	width, height, err := getImageDimensions(imagePath)
	if err != nil {
		return fmt.Errorf("failed to get image dimensions: %v", err)
	}
	
	log.Printf("Original image dimensions: %dx%d", width, height)
	
	// Calculate target dimensions based on aspect ratio
	targetWidth, targetHeight := calculateTargetDimensions(width, height, aspectRatio)
	log.Printf("Target dimensions for %s: %dx%d", aspectRatio, targetWidth, targetHeight)
	
	// Create video filter for scaling and padding
	videoFilter := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:black", 
		targetWidth, targetHeight, targetWidth, targetHeight)
	
	// FFmpeg command to create video from image with aspect ratio adjustment
	cmd := exec.Command("ffmpeg", 
		"-y", // overwrite output file
		"-loop", "1",
		"-i", imagePath,
		"-vf", videoFilter, // apply video filter for aspect ratio
		"-t", fmt.Sprintf("%d", duration), // duration in seconds
		"-pix_fmt", "yuv420p",
		"-r", "30", // 30 fps
		"-crf", "20", // constant rate factor for quality
		"-preset", "medium", // encoding preset
		tempVideoPath)
	
	log.Printf("Executing FFmpeg video creation command: %s", cmd.String())
	
	// Execute video creation command
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("FFmpeg video creation error: %v, output: %s", err, string(output))
	}
	
	log.Printf("Video created successfully: %s with dimensions %dx%d", tempVideoPath, width, height)
	defer os.Remove(tempVideoPath) // Clean up temporary video file
	
	// Step 2: Add subtitles to the video
	err = addSubtitleWithFFmpegAdvanced(tempVideoPath, subtitleText, position, fontSize, fontColor, chineseFont, englishFont, outputPath)
	if err != nil {
		return fmt.Errorf("failed to add subtitles: %v", err)
	}
	
	log.Printf("Video with subtitles created successfully: %s", outputPath)
	return nil
}

// calculateTargetDimensions calculates target video dimensions based on aspect ratio
func calculateTargetDimensions(originalWidth, originalHeight int, aspectRatio string) (int, int) {
	var targetWidth, targetHeight int
	
	switch aspectRatio {
	case "16:9":
		targetWidth, targetHeight = 1920, 1080
	case "9:16":
		targetWidth, targetHeight = 1080, 1920
	case "1:1":
		targetWidth, targetHeight = 1080, 1080
	case "4:3":
		targetWidth, targetHeight = 1440, 1080
	case "3:4":
		targetWidth, targetHeight = 1080, 1440
	default:
		// Default to 16:9 if unknown aspect ratio
		targetWidth, targetHeight = 1920, 1080
		log.Printf("Unknown aspect ratio %s, defaulting to 16:9", aspectRatio)
	}
	
	return targetWidth, targetHeight
}

// getVideoDuration uses FFprobe to get video duration in seconds
func getVideoDuration(videoPath string) (int, error) {
	cmd := exec.Command("ffprobe", 
		"-v", "quiet",
		"-print_format", "json",
		"-show_format",
		videoPath)
	
	output, err := cmd.Output()
	if err != nil {
		return 0, fmt.Errorf("ffprobe error: %v", err)
	}
	
	var result struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	
	if err := json.Unmarshal(output, &result); err != nil {
		return 0, fmt.Errorf("failed to parse ffprobe output: %v", err)
	}
	
	if result.Format.Duration == "" {
		return 0, fmt.Errorf("no duration found in video")
	}
	
	// Parse duration as float and convert to int seconds
	var duration float64
	if _, err := fmt.Sscanf(result.Format.Duration, "%f", &duration); err != nil {
		return 0, fmt.Errorf("failed to parse duration: %v", err)
	}
	
	return int(duration), nil
}

// formatSRTTime formats seconds to SRT time format (HH:MM:SS,mmm)
func formatSRTTime(seconds int) string {
	hours := seconds / 3600
	minutes := (seconds % 3600) / 60
	secs := seconds % 60
	return fmt.Sprintf("%02d:%02d:%02d,000", hours, minutes, secs)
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