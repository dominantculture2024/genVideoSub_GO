package main

import (
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type Task struct {
	ID        string                 `json:"id"`
	Type      string                 `json:"type"`
	Status    string                 `json:"status"`
	Payload   map[string]interface{} `json:"payload"`
	Priority  int                    `json:"priority"`
	CreatedAt time.Time              `json:"created_at"`
	UpdatedAt time.Time              `json:"updated_at"`
	ExpiresAt time.Time              `json:"expires_at"`
}

type MemoryStore struct {
	tasks sync.Map
	mu    sync.RWMutex
}

var store = &MemoryStore{}

func main() {
	// Start cleanup goroutine
	go cleanupExpiredTasks()

	r := gin.Default()

	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"status":  "healthy",
			"service": "task-manager",
		})
	})

	r.POST("/tasks", createTaskHandler)
	r.GET("/tasks/:id", getTaskHandler)
	r.PUT("/tasks/:id/status", updateTaskStatusHandler)

	log.Println("Task Manager starting on :8001")
	log.Fatal(r.Run(":8001"))
}

func createTaskHandler(c *gin.Context) {
	var req struct {
		Type     string                 `json:"type" binding:"required"`
		Payload  map[string]interface{} `json:"payload" binding:"required"`
		Priority int                    `json:"priority"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	task := &Task{
		ID:        uuid.New().String(),
		Type:      req.Type,
		Status:    "pending",
		Payload:   req.Payload,
		Priority:  req.Priority,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
		ExpiresAt: time.Now().Add(24 * time.Hour), // 24小時後過期
	}

	store.tasks.Store(task.ID, task)

	c.JSON(http.StatusCreated, task)
}

func getTaskHandler(c *gin.Context) {
	id := c.Param("id")
	value, exists := store.tasks.Load(id)
	if !exists {
		c.JSON(http.StatusNotFound, gin.H{"error": "Task not found"})
		return
	}

	task := value.(*Task)
	c.JSON(http.StatusOK, task)
}

func updateTaskStatusHandler(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		Status string `json:"status" binding:"required"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	value, exists := store.tasks.Load(id)
	if !exists {
		c.JSON(http.StatusNotFound, gin.H{"error": "Task not found"})
		return
	}

	task := value.(*Task)
	task.Status = req.Status
	task.UpdatedAt = time.Now()
	store.tasks.Store(id, task)

	c.JSON(http.StatusOK, task)
}

func cleanupExpiredTasks() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()

	for range ticker.C {
		now := time.Now()
		store.tasks.Range(func(key, value interface{}) bool {
			task := value.(*Task)
			if now.After(task.ExpiresAt) {
				store.tasks.Delete(key)
				log.Printf("Cleaned up expired task: %s", task.ID)
			}
			return true
		})
	}
}