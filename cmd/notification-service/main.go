package main

import (
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type Notification struct {
	ID        string                 `json:"id"`
	Type      string                 `json:"type"`      // email, webhook, sms, push
	Recipient string                 `json:"recipient"`
	Subject   string                 `json:"subject"`
	Message   string                 `json:"message"`
	Data      map[string]interface{} `json:"data,omitempty"`
	Status    string                 `json:"status"`
	Retries   int                    `json:"retries"`
	MaxRetries int                   `json:"max_retries"`
	CreatedAt time.Time              `json:"created_at"`
	SentAt    *time.Time             `json:"sent_at,omitempty"`
	ExpiresAt time.Time              `json:"expires_at"`
	Error     string                 `json:"error,omitempty"`
}

type MemoryStore struct {
	notifications sync.Map
	mu            sync.RWMutex
}

var store = &MemoryStore{}

func main() {
	// Start cleanup and retry goroutines
	go cleanupExpiredNotifications()
	go retryFailedNotifications()

	r := gin.Default()

	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"status":  "healthy",
			"service": "notification-service",
		})
	})

	r.POST("/send", sendNotificationHandler)
	r.GET("/notifications/:id", getNotificationHandler)
	r.GET("/notifications", listNotificationsHandler)
	r.POST("/batch-send", batchSendHandler)

	log.Println("Notification Service starting on :8007")
	log.Fatal(r.Run(":8007"))
}

func sendNotificationHandler(c *gin.Context) {
	var req struct {
		Type      string                 `json:"type" binding:"required"`
		Recipient string                 `json:"recipient" binding:"required"`
		Subject   string                 `json:"subject"`
		Message   string                 `json:"message" binding:"required"`
		Data      map[string]interface{} `json:"data"`
		Async     bool                   `json:"async"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// 驗證通知類型
	if !isValidNotificationType(req.Type) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid notification type"})
		return
	}

	// 創建通知記錄
	notification := &Notification{
		ID:         uuid.New().String(),
		Type:       req.Type,
		Recipient:  req.Recipient,
		Subject:    req.Subject,
		Message:    req.Message,
		Data:       req.Data,
		Status:     "pending",
		Retries:    0,
		MaxRetries: 3,
		CreatedAt:  time.Now(),
		ExpiresAt:  time.Now().Add(24 * time.Hour), // 24小時後過期
	}

	store.notifications.Store(notification.ID, notification)

	if req.Async {
		// 異步發送
		go processNotification(notification)
		c.JSON(http.StatusAccepted, gin.H{
			"notification_id": notification.ID,
			"status":          "processing",
		})
	} else {
		// 同步發送
		processNotification(notification)
		c.JSON(http.StatusOK, notification)
	}
}

func batchSendHandler(c *gin.Context) {
	var req struct {
		Notifications []struct {
			Type      string                 `json:"type" binding:"required"`
			Recipient string                 `json:"recipient" binding:"required"`
			Subject   string                 `json:"subject"`
			Message   string                 `json:"message" binding:"required"`
			Data      map[string]interface{} `json:"data"`
		} `json:"notifications" binding:"required"`
		Async bool `json:"async"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	var notificationIDs []string
	var notifications []*Notification

	for _, notifReq := range req.Notifications {
		if !isValidNotificationType(notifReq.Type) {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("Invalid notification type: %s", notifReq.Type)})
			return
		}

		notification := &Notification{
			ID:         uuid.New().String(),
			Type:       notifReq.Type,
			Recipient:  notifReq.Recipient,
			Subject:    notifReq.Subject,
			Message:    notifReq.Message,
			Data:       notifReq.Data,
			Status:     "pending",
			Retries:    0,
			MaxRetries: 3,
			CreatedAt:  time.Now(),
			ExpiresAt:  time.Now().Add(24 * time.Hour),
		}

		store.notifications.Store(notification.ID, notification)
		notificationIDs = append(notificationIDs, notification.ID)
		notifications = append(notifications, notification)
	}

	if req.Async {
		// 異步批量發送
		for _, notification := range notifications {
			go processNotification(notification)
		}
		c.JSON(http.StatusAccepted, gin.H{
			"notification_ids": notificationIDs,
			"status":           "processing",
			"count":            len(notificationIDs),
		})
	} else {
		// 同步批量發送
		for _, notification := range notifications {
			processNotification(notification)
		}
		c.JSON(http.StatusOK, gin.H{
			"notifications": notifications,
			"count":         len(notifications),
		})
	}
}

func getNotificationHandler(c *gin.Context) {
	id := c.Param("id")
	value, exists := store.notifications.Load(id)
	if !exists {
		c.JSON(http.StatusNotFound, gin.H{"error": "Notification not found"})
		return
	}

	notification := value.(*Notification)
	c.JSON(http.StatusOK, notification)
}

func listNotificationsHandler(c *gin.Context) {
	status := c.Query("status")
	notifType := c.Query("type")

	var notifications []*Notification

	store.notifications.Range(func(key, value interface{}) bool {
		notification := value.(*Notification)
		
		// 過濾條件
		if status != "" && notification.Status != status {
			return true
		}
		if notifType != "" && notification.Type != notifType {
			return true
		}

		notifications = append(notifications, notification)
		return true
	})

	c.JSON(http.StatusOK, gin.H{
		"notifications": notifications,
		"count":         len(notifications),
	})
}

func processNotification(notification *Notification) {
	defer func() {
		if r := recover(); r != nil {
			notification.Status = "failed"
			notification.Error = fmt.Sprintf("Panic: %v", r)
			store.notifications.Store(notification.ID, notification)
			log.Printf("Notification processing failed for %s: %v", notification.ID, r)
		}
	}()

	notification.Status = "processing"
	store.notifications.Store(notification.ID, notification)

	log.Printf("Processing notification %s (type: %s, recipient: %s)", notification.ID, notification.Type, notification.Recipient)

	var err error
	switch notification.Type {
	case "email":
		err = sendEmail(notification)
	case "webhook":
		err = sendWebhook(notification)
	case "sms":
		err = sendSMS(notification)
	case "push":
		err = sendPushNotification(notification)
	default:
		err = fmt.Errorf("unsupported notification type: %s", notification.Type)
	}

	if err != nil {
		notification.Status = "failed"
		notification.Error = err.Error()
		log.Printf("Notification failed for %s: %v", notification.ID, err)
	} else {
		notification.Status = "sent"
		now := time.Now()
		notification.SentAt = &now
		log.Printf("Notification sent successfully for %s", notification.ID)
	}

	store.notifications.Store(notification.ID, notification)
}

func sendEmail(notification *Notification) error {
	// 模擬郵件發送
	log.Printf("Sending email to %s: %s", notification.Recipient, notification.Subject)
	log.Printf("Message: %s", notification.Message)
	
	// 模擬發送時間
	time.Sleep(1 * time.Second)
	
	// 模擬成功率（90%成功）
	if time.Now().UnixNano()%10 == 0 {
		return fmt.Errorf("email delivery failed")
	}
	
	return nil
}

func sendWebhook(notification *Notification) error {
	// 模擬Webhook發送
	log.Printf("Sending webhook to %s", notification.Recipient)
	log.Printf("Payload: %s", notification.Message)
	
	// 模擬發送時間
	time.Sleep(500 * time.Millisecond)
	
	// 模擬成功率（95%成功）
	if time.Now().UnixNano()%20 == 0 {
		return fmt.Errorf("webhook delivery failed")
	}
	
	return nil
}

func sendSMS(notification *Notification) error {
	// 模擬SMS發送
	log.Printf("Sending SMS to %s: %s", notification.Recipient, notification.Message)
	
	// 模擬發送時間
	time.Sleep(2 * time.Second)
	
	// 模擬成功率（85%成功）
	if time.Now().UnixNano()%7 == 0 {
		return fmt.Errorf("SMS delivery failed")
	}
	
	return nil
}

func sendPushNotification(notification *Notification) error {
	// 模擬推送通知發送
	log.Printf("Sending push notification to %s: %s", notification.Recipient, notification.Message)
	
	// 模擬發送時間
	time.Sleep(300 * time.Millisecond)
	
	// 模擬成功率（98%成功）
	if time.Now().UnixNano()%50 == 0 {
		return fmt.Errorf("push notification delivery failed")
	}
	
	return nil
}

func isValidNotificationType(notifType string) bool {
	validTypes := []string{"email", "webhook", "sms", "push"}
	for _, validType := range validTypes {
		if notifType == validType {
			return true
		}
	}
	return false
}

func retryFailedNotifications() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()

	for range ticker.C {
		store.notifications.Range(func(key, value interface{}) bool {
			notification := value.(*Notification)
			if notification.Status == "failed" && notification.Retries < notification.MaxRetries {
				notification.Retries++
				notification.Status = "retrying"
				store.notifications.Store(key, notification)
				log.Printf("Retrying notification %s (attempt %d/%d)", notification.ID, notification.Retries, notification.MaxRetries)
				go processNotification(notification)
			}
			return true
		})
	}
}

func cleanupExpiredNotifications() {
	ticker := time.NewTicker(1 * time.Hour)
	defer ticker.Stop()

	for range ticker.C {
		now := time.Now()
		store.notifications.Range(func(key, value interface{}) bool {
			notification := value.(*Notification)
			if now.After(notification.ExpiresAt) {
				store.notifications.Delete(key)
				log.Printf("Cleaned up expired notification: %s", notification.ID)
			}
			return true
		})
	}
}