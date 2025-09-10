package main

import (
	"log"
	"net/http"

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
	c.JSON(http.StatusOK, gin.H{"task_id": taskId, "download_url": "http://localhost:8005/files/" + taskId})
}

func simpleVideoHandler(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"message": "Simple video endpoint"})
}