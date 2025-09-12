package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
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
	}

	log.Println("API Gateway starting on :8000")
	log.Fatal(r.Run(":8000"))
}

func generateVideoHandler(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"message": "Generate video endpoint"})
}

func getStatusHandler(c *gin.Context) {
	taskId := c.Param("taskId")
	c.JSON(http.StatusOK, gin.H{"task_id": taskId, "status": "processing"})
}

func downloadHandler(c *gin.Context) {
	taskId := c.Param("taskId")
	
	// 構建字幕視頻文件路徑
	subtitledVideoPath := filepath.Join("..", "..", "temp", "subtitled", taskId+"_subtitled.mp4")
	
	// 檢查文件是否存在
	if _, err := os.Stat(subtitledVideoPath); os.IsNotExist(err) {
		c.JSON(http.StatusNotFound, gin.H{"error": "Video file not found"})
		return
	}
	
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

	// Generate task ID
	taskID := uuid.New().String()

	// Create temp directories if they don't exist
	createTempDirs()

	// Step 1: Download image
	imagePath, err := downloadImage(req.ImageURL, taskID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to download image: " + err.Error()})
		return
	}

	// Step 2: Process image (call image processor service)
	processedImagePath, err := processImage(imagePath, taskID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to process image: " + err.Error()})
		return
	}

	// Step 3: Generate video (call video generator service)
	videoPath, err := generateVideo(processedImagePath, taskID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate video: " + err.Error()})
		return
	}

	// Step 4: Add subtitles (call subtitle processor service)
	subtitledVideoPath, err := addSubtitles(videoPath, req.SubtitleText, taskID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to add subtitles: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":              "Video generated successfully",
		"task_id":              taskID,
		"subtitled_video_path": subtitledVideoPath,
		"download_url":         fmt.Sprintf("http://localhost:8000/api/v1/download/%s", taskID),
	})
}

func createTempDirs() {
	dirs := []string{"temp/downloads", "temp/images", "temp/processed", "temp/videos", "temp/subtitled", "temp/uploads"}
	for _, dir := range dirs {
		os.MkdirAll(dir, 0755)
	}
}

func downloadImage(imageURL, taskID string) (string, error) {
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
		return copyLocalImage(localPath, taskID)
	} else if filepath.IsAbs(imageURL) {
		// Direct absolute path
		return copyLocalImage(imageURL, taskID)
	}

	// Handle HTTP/HTTPS URLs
	resp, err := http.Get(imageURL)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("failed to download image: status %d", resp.StatusCode)
	}

	// Save image to temp/downloads
	imagePath := filepath.Join("temp", "downloads", taskID+"_image.png")
	file, err := os.Create(imagePath)
	if err != nil {
		return "", err
	}
	defer file.Close()

	_, err = io.Copy(file, resp.Body)
	if err != nil {
		return "", err
	}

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
	// Create subtitled video file using FFmpeg
	// Use relative paths to avoid Windows path issues with FFmpeg
	subtitledPath := filepath.Join("..", "..", "temp", "subtitled", taskID+"_subtitled.mp4")
	
	// Create SRT subtitle file with proper UTF-8 encoding using relative path
	srtFile := filepath.Join("..", "..", "temp", taskID+"_subtitle.srt")
	
	// Ensure temp and subtitled directories exist
	tempDir := filepath.Join("..", "..", "temp")
	subtitledDir := filepath.Join("..", "..", "temp", "subtitled")
	os.MkdirAll(tempDir, 0755)
	os.MkdirAll(subtitledDir, 0755)
	
	// Create SRT content with proper format
	// SRT format: sequence number, time range, subtitle text, blank line
	srtContent := fmt.Sprintf("1\n00:00:00,000 --> 00:00:05,000\n%s\n\n", subtitleText)
	
	// Write SRT file with UTF-8 BOM for proper encoding recognition
	// UTF-8 BOM: 0xEF, 0xBB, 0xBF
	utf8BOM := []byte{0xEF, 0xBB, 0xBF}
	srtBytes := append(utf8BOM, []byte(srtContent)...)
	err := os.WriteFile(srtFile, srtBytes, 0644)
	if err != nil {
		return "", fmt.Errorf("failed to create SRT file: %v", err)
	}
	
	// Log SRT file creation for debugging
	log.Printf("Created SRT file: %s", srtFile)
	log.Printf("SRT content: %s", srtContent)
	defer os.Remove(srtFile) // Clean up temporary file
	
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
	
	// Convert Windows path to Unix-style path for FFmpeg
	// FFmpeg on Windows prefers forward slashes
	srtFileForFFmpeg := strings.ReplaceAll(srtFile, "\\", "/")
	
	// Use subtitles filter with SRT file and explicit UTF-8 encoding
	// Add charenc parameter to explicitly specify UTF-8 encoding
	var subtitlesFilter string
	if fontPath != "" {
		// Use specific font file for Chinese character support with UTF-8 encoding
		subtitlesFilter = fmt.Sprintf("subtitles='%s':charenc=UTF-8:force_style='FontName=Microsoft JhengHei,FontSize=32,PrimaryColour=&Hffffff,OutlineColour=&H000000,Outline=2'", srtFileForFFmpeg)
	} else {
		// Use default system font with UTF-8 encoding
		subtitlesFilter = fmt.Sprintf("subtitles='%s':charenc=UTF-8:force_style='FontSize=32,PrimaryColour=&Hffffff,OutlineColour=&H000000,Outline=2'", srtFileForFFmpeg)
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
		subtitledPath)
	
	log.Printf("Executing FFmpeg SRT subtitle command: %s", cmd.String())
	log.Printf("Original subtitle text: %s", subtitleText)
	log.Printf("Using font: %s", fontPath)
	log.Printf("SRT file: %s", srtFile)
	log.Printf("SRT content: %s", srtContent)
	
	// Execute command
	output, err := cmd.CombinedOutput()
	if err != nil {
		log.Printf("FFmpeg SRT subtitle command failed: %v", err)
		log.Printf("FFmpeg SRT subtitle output: %s", string(output))
		return "", fmt.Errorf("FFmpeg SRT subtitle error: %v, output: %s", err, string(output))
	}
	
	log.Printf("SRT subtitled video generated successfully: %s", subtitledPath)
	return subtitledPath, nil
}

func testVideoHandler(c *gin.Context) {
	var req TestVideoRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Generate task ID
	taskID := uuid.New().String()

	// Create temp directories if they don't exist
	createTestTempDirs()

	// Step 1: Generate test video with test info
	videoPath, err := generateTestVideo(req.TestInfo, req.BackgroundColor, taskID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate test video: " + err.Error()})
		return
	}

	// Step 2: Add subtitles to the test video
	subtitledVideoPath, err := addSubtitles(videoPath, req.SubtitleText, taskID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to add subtitles: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":              "Test video generated successfully",
		"task_id":              taskID,
		"test_info":            req.TestInfo,
		"subtitled_video_path": subtitledVideoPath,
		"download_url":         fmt.Sprintf("http://localhost:8000/api/v1/download/%s", taskID),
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