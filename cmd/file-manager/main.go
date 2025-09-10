package main

import (
	"fmt"
	"io"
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

type FileRecord struct {
	ID        string    `json:"id"`
	Filename  string    `json:"filename"`
	Path      string    `json:"path"`
	Size      int64     `json:"size"`
	MimeType  string    `json:"mime_type"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

type MemoryStore struct {
	files sync.Map
	mu    sync.RWMutex
}

var store = &MemoryStore{}

func main() {
	// 確保存儲目錄存在
	os.MkdirAll("./temp/uploads", 0755)
	os.MkdirAll("./temp/downloads", 0755)
	os.MkdirAll("./temp/processed", 0755)

	// Start cleanup goroutine
	go cleanupExpiredFiles()

	r := gin.Default()

	// 設置最大上傳大小 (100MB)
	r.MaxMultipartMemory = 100 << 20

	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"status":  "healthy",
			"service": "file-manager",
		})
	})

	r.POST("/upload", uploadFileHandler)
	r.GET("/download/:id", downloadFileHandler)
	r.GET("/files/:id", getFileInfoHandler)
	r.DELETE("/files/:id", deleteFileHandler)
	r.GET("/files", listFilesHandler)

	log.Println("File Manager starting on :8005")
	log.Fatal(r.Run(":8005"))
}

func uploadFileHandler(c *gin.Context) {
	file, header, err := c.Request.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "No file uploaded"})
		return
	}
	defer file.Close()

	// 生成唯一ID和文件路徑
	fileID := uuid.New().String()
	fileExt := filepath.Ext(header.Filename)
	filename := fmt.Sprintf("%s%s", fileID, fileExt)
	filePath := filepath.Join("./temp/uploads", filename)

	// 創建目標文件
	dst, err := os.Create(filePath)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create file"})
		return
	}
	defer dst.Close()

	// 複製文件內容
	size, err := io.Copy(dst, file)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save file"})
		return
	}

	// 檢測MIME類型
	mimeType := detectMimeType(header.Filename)

	// 創建文件記錄
	fileRecord := &FileRecord{
		ID:        fileID,
		Filename:  header.Filename,
		Path:      filePath,
		Size:      size,
		MimeType:  mimeType,
		Status:    "uploaded",
		CreatedAt: time.Now(),
		ExpiresAt: time.Now().Add(24 * time.Hour), // 24小時後過期
	}

	store.files.Store(fileID, fileRecord)

	c.JSON(http.StatusOK, gin.H{
		"file_id":  fileID,
		"filename": header.Filename,
		"size":     size,
		"mime_type": mimeType,
		"status":   "uploaded",
	})
}

func downloadFileHandler(c *gin.Context) {
	fileID := c.Param("id")
	value, exists := store.files.Load(fileID)
	if !exists {
		c.JSON(http.StatusNotFound, gin.H{"error": "File not found"})
		return
	}

	fileRecord := value.(*FileRecord)

	// 檢查文件是否存在
	if _, err := os.Stat(fileRecord.Path); os.IsNotExist(err) {
		c.JSON(http.StatusNotFound, gin.H{"error": "File not found on disk"})
		return
	}

	// 設置響應頭
	c.Header("Content-Description", "File Transfer")
	c.Header("Content-Transfer-Encoding", "binary")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%s", fileRecord.Filename))
	c.Header("Content-Type", fileRecord.MimeType)

	// 發送文件
	c.File(fileRecord.Path)
}

func getFileInfoHandler(c *gin.Context) {
	fileID := c.Param("id")
	value, exists := store.files.Load(fileID)
	if !exists {
		c.JSON(http.StatusNotFound, gin.H{"error": "File not found"})
		return
	}

	fileRecord := value.(*FileRecord)
	c.JSON(http.StatusOK, fileRecord)
}

func deleteFileHandler(c *gin.Context) {
	fileID := c.Param("id")
	value, exists := store.files.Load(fileID)
	if !exists {
		c.JSON(http.StatusNotFound, gin.H{"error": "File not found"})
		return
	}

	fileRecord := value.(*FileRecord)

	// 刪除磁盤上的文件
	if err := os.Remove(fileRecord.Path); err != nil && !os.IsNotExist(err) {
		log.Printf("Failed to delete file %s: %v", fileRecord.Path, err)
	}

	// 從內存中刪除記錄
	store.files.Delete(fileID)

	c.JSON(http.StatusOK, gin.H{
		"message": "File deleted successfully",
		"file_id": fileID,
	})
}

func listFilesHandler(c *gin.Context) {
	var files []*FileRecord

	store.files.Range(func(key, value interface{}) bool {
		fileRecord := value.(*FileRecord)
		files = append(files, fileRecord)
		return true
	})

	c.JSON(http.StatusOK, gin.H{
		"files": files,
		"count": len(files),
	})
}

func detectMimeType(filename string) string {
	ext := strings.ToLower(filepath.Ext(filename))
	switch ext {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".mp4":
		return "video/mp4"
	case ".avi":
		return "video/avi"
	case ".mov":
		return "video/quicktime"
	case ".wmv":
		return "video/x-ms-wmv"
	case ".flv":
		return "video/x-flv"
	case ".webm":
		return "video/webm"
	case ".mp3":
		return "audio/mpeg"
	case ".wav":
		return "audio/wav"
	case ".ogg":
		return "audio/ogg"
	case ".txt":
		return "text/plain"
	case ".json":
		return "application/json"
	case ".xml":
		return "application/xml"
	case ".pdf":
		return "application/pdf"
	case ".zip":
		return "application/zip"
	case ".rar":
		return "application/x-rar-compressed"
	default:
		return "application/octet-stream"
	}
}

func cleanupExpiredFiles() {
	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()

	for range ticker.C {
		now := time.Now()
		store.files.Range(func(key, value interface{}) bool {
			fileRecord := value.(*FileRecord)
			if now.After(fileRecord.ExpiresAt) {
				// 刪除磁盤上的文件
				if err := os.Remove(fileRecord.Path); err != nil && !os.IsNotExist(err) {
					log.Printf("Failed to delete expired file %s: %v", fileRecord.Path, err)
				}
				// 從內存中刪除記錄
				store.files.Delete(key)
				log.Printf("Cleaned up expired file: %s (%s)", fileRecord.ID, fileRecord.Filename)
			}
			return true
		})
	}
}

// 輔助函數：獲取文件大小
func getFileSize(path string) (int64, error) {
	fileInfo, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return fileInfo.Size(), nil
}

// 輔助函數：檢查文件是否存在
func fileExists(path string) bool {
	_, err := os.Stat(path)
	return !os.IsNotExist(err)
}

// 輔助函數：創建目錄（如果不存在）
func ensureDir(dirPath string) error {
	return os.MkdirAll(dirPath, 0755)
}

// 輔助函數：移動文件
func moveFile(src, dst string) error {
	// 確保目標目錄存在
	if err := ensureDir(filepath.Dir(dst)); err != nil {
		return err
	}

	// 嘗試重命名（如果在同一文件系統上）
	if err := os.Rename(src, dst); err == nil {
		return nil
	}

	// 如果重命名失敗，則複製後刪除
	srcFile, err := os.Open(src)
	if err != nil {
		return err
	}
	defer srcFile.Close()

	dstFile, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer dstFile.Close()

	if _, err := io.Copy(dstFile, srcFile); err != nil {
		return err
	}

	return os.Remove(src)
}