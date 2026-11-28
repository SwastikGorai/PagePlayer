package api

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	maxBody    = 64 << 10
	maxArtwork = 3 << 20
)

var (
	ipLimitPerMin  = 300
	keyLimitPerMin = 3000
)

func RequestLog(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		b := make([]byte, 8)
		rand.Read(b)
		id := hex.EncodeToString(b)
		c.Header("X-Request-Id", id)
		start := time.Now()
		defer func() {
			if p := recover(); p != nil {
				log.Error("panic", "request_id", id, "path", c.Request.URL.Path, "panic", p)
				c.AbortWithStatusJSON(http.StatusInternalServerError, ErrorResponse{"internal error"})
			}
			if c.Request.URL.Path != "/healthz" {
				log.Info("request", "request_id", id, "method", c.Request.Method, "path", c.Request.URL.Path,
					"status", c.Writer.Status(), "ms", time.Since(start).Milliseconds())
			}
		}()
		limit := int64(maxBody)
		if strings.HasSuffix(c.Request.URL.Path, "/artwork") {
			limit = maxArtwork
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
		c.Next()
	}
}

var badgePaths = []string{"/v1/resolve", "/v1/jobs/", "/v1/sites/"}

func badgePath(path string) bool {
	for _, prefix := range badgePaths {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

func Preflight() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method != http.MethodOptions || !badgePath(c.Request.URL.Path) {
			c.Next()
			return
		}
		c.Header("Access-Control-Allow-Origin", c.GetHeader("Origin"))
		c.Header("Access-Control-Allow-Methods", "GET, POST")
		c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization")
		c.Header("Access-Control-Max-Age", "600")
		c.Header("Vary", "Origin")
		c.AbortWithStatus(http.StatusNoContent)
	}
}

func AdminAuth(token string) gin.HandlerFunc {
	return func(c *gin.Context) {
		switch {
		case token == "":
			c.AbortWithStatusJSON(http.StatusNotFound, ErrorResponse{"the admin API is disabled: set ADMIN_TOKEN"})
		case subtle.ConstantTimeCompare([]byte(bearer(c)), []byte(token)) != 1:
			c.AbortWithStatusJSON(http.StatusUnauthorized, ErrorResponse{"invalid admin token"})
		default:
			c.Next()
		}
	}
}

func bearer(c *gin.Context) string {
	token, _ := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	return token
}

type RateLimiter struct {
	mu     sync.Mutex
	window int64
	counts map[string]int
}

func (l *RateLimiter) allow(key string, limit int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now := time.Now().Unix() / 60; now != l.window || l.counts == nil {
		l.window, l.counts = now, map[string]int{}
	}
	l.counts[key]++
	return l.counts[key] <= limit
}

func (l *RateLimiter) reject(c *gin.Context, key string, limit int) bool {
	if l.allow(key, limit) {
		return false
	}
	c.Header("Retry-After", "60")
	c.AbortWithStatusJSON(http.StatusTooManyRequests, ErrorResponse{"rate limit exceeded"})
	return true
}

func (l *RateLimiter) PerIP() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !l.reject(c, "ip:"+c.ClientIP(), ipLimitPerMin) {
			c.Next()
		}
	}
}
