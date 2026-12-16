package middleware

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

const (
	BotClientContextKey       = "bot_ops_client"
	BotOpsMaxClockSkewSeconds = 60
	BotOpsNonceTTLSeconds     = 120
	BotOpsMaxBodyBytes        = 1 << 20 // 1 MiB
)

var (
	botNonceMu     sync.Mutex
	botNonceMemory = map[string]int64{}
)

// ResetBotNonceMemory clears in-memory replay nonces (for tests).
func ResetBotNonceMemory() {
	botNonceMu.Lock()
	botNonceMemory = map[string]int64{}
	botNonceMu.Unlock()
}

func claimBotNonce(botId, nonce string) bool {
	key := "botops:nonce:" + botId + ":" + nonce
	if common.RedisEnabled && common.RDB != nil {
		ok, err := common.RDB.SetNX(context.Background(), key, "1", BotOpsNonceTTLSeconds*time.Second).Result()
		if err == nil {
			return ok
		}
	}

	now := time.Now().Unix()
	botNonceMu.Lock()
	defer botNonceMu.Unlock()
	// Opportunistic sweep
	if len(botNonceMemory) > 4096 {
		for k, exp := range botNonceMemory {
			if exp <= now {
				delete(botNonceMemory, k)
			}
		}
	}
	if exp, exists := botNonceMemory[key]; exists && exp > now {
		return false
	}
	botNonceMemory[key] = now + BotOpsNonceTTLSeconds
	return true
}

// ComputeBotOpsSignature computes canonical HMAC-SHA256 hex signature for Bot Ops requests.
func ComputeBotOpsSignature(secret, method, requestURI, timestamp, nonce string, rawBody []byte) string {
	bodySum := sha256.Sum256(rawBody)
	canonical := strings.ToUpper(method) + "\n" +
		requestURI + "\n" +
		timestamp + "\n" +
		nonce + "\n" +
		hex.EncodeToString(bodySum[:])
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(canonical))
	return hex.EncodeToString(mac.Sum(nil))
}

// BotOpsAuth verifies HMAC-SHA256 signature, clock skew, nonce replay, IP allowlist, and optional scope.
func BotOpsAuth(requiredScopes ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		cfg := model.GetBotOpsSettings()
		if !cfg.Enabled {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{
				"success": false,
				"code":    "bot_ops_disabled",
				"message": "智械审计台 Bot 接口当前已关闭",
			})
			return
		}

		botId := strings.TrimSpace(c.GetHeader("X-Bot-Id"))
		tsStr := strings.TrimSpace(c.GetHeader("X-Bot-Timestamp"))
		nonce := strings.TrimSpace(c.GetHeader("X-Bot-Nonce"))
		sig := strings.ToLower(strings.TrimSpace(c.GetHeader("X-Bot-Signature")))
		if botId == "" || tsStr == "" || nonce == "" || sig == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"success": false,
				"code":    "missing_auth_headers",
				"message": "缺少 Bot 签名鉴权请求头",
			})
			return
		}
		if len(nonce) < 8 || len(nonce) > 128 {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"success": false,
				"code":    "invalid_nonce",
				"message": "无效的请求随机数",
			})
			return
		}

		tsVal, err := strconv.ParseInt(tsStr, 10, 64)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"success": false,
				"code":    "invalid_timestamp",
				"message": "无效的请求时间戳",
			})
			return
		}
		if math.Abs(float64(time.Now().Unix()-tsVal)) > BotOpsMaxClockSkewSeconds {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"success": false,
				"code":    "timestamp_expired",
				"message": "请求时间戳超出允许偏差范围",
			})
			return
		}

		client, err := model.GetBotClientByBotId(botId)
		if err != nil || !client.Enabled {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"success": false,
				"code":    "invalid_bot_client",
				"message": "Bot 客户端不存在或已停用",
			})
			return
		}
		if !client.IsIPAllowed(c.ClientIP()) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
				"success": false,
				"code":    "ip_not_allowed",
				"message": "来源 IP 不在 Bot 允许白名单内",
			})
			return
		}

		if len(requiredScopes) > 0 {
			matched := false
			for _, scope := range requiredScopes {
				if client.HasScope(scope) {
					matched = true
					break
				}
			}
			if !matched {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
					"success": false,
					"code":    "scope_forbidden",
					"message": "当前 Bot 未授予此接口权限范围",
				})
				return
			}
		}

		secret, err := model.DecryptBotSecret(client.SecretEncrypted)
		if err != nil || secret == "" {
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{
				"success": false,
				"code":    "secret_decrypt_failed",
				"message": "Bot 密钥校验异常",
			})
			return
		}

		var rawBody []byte
		if c.Request.Body != nil {
			limited := io.LimitReader(c.Request.Body, BotOpsMaxBodyBytes+1)
			rawBody, err = io.ReadAll(limited)
			if err != nil {
				c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{
					"success": false,
					"code":    "read_body_failed",
					"message": "读取请求体失败",
				})
				return
			}
			if len(rawBody) > BotOpsMaxBodyBytes {
				c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{
					"success": false,
					"code":    "body_too_large",
					"message": "请求体超过限制",
				})
				return
			}
			c.Request.Body = io.NopCloser(bytes.NewReader(rawBody))
		}

		expectedSig := ComputeBotOpsSignature(secret, c.Request.Method, c.Request.URL.RequestURI(), tsStr, nonce, rawBody)
		if !hmac.Equal([]byte(sig), []byte(expectedSig)) {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"success": false,
				"code":    "invalid_signature",
				"message": "Bot HMAC 签名校验失败",
			})
			return
		}

		if !claimBotNonce(client.BotId, nonce) {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"success": false,
				"code":    "nonce_replayed",
				"message": "检测到重复请求随机数，已拦截重放",
			})
			return
		}

		c.Set(BotClientContextKey, client)
		go model.TouchBotClientLastSeen(client.Id)
		c.Next()
	}
}

// GetBotClientFromContext extracts the authenticated BotClient set by BotOpsAuth.
func GetBotClientFromContext(c *gin.Context) (*model.BotClient, bool) {
	v, ok := c.Get(BotClientContextKey)
	if !ok {
		return nil, false
	}
	client, ok := v.(*model.BotClient)
	return client, ok
}
