package controller

import (
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

const channelSuccessRatesCacheTTL = 60 * time.Second

type channelSuccessRatesCacheEntry struct {
	result    *model.ChannelSuccessRatesResult
	fetchedAt time.Time
}

var (
	channelSuccessRatesCacheMu sync.Mutex
	channelSuccessRatesCache   = make(map[int]channelSuccessRatesCacheEntry)
	loadChannelSuccessRates    = model.GetChannelSuccessRates
)

func resetChannelSuccessRatesCache() {
	channelSuccessRatesCacheMu.Lock()
	clear(channelSuccessRatesCache)
	channelSuccessRatesCacheMu.Unlock()
}

// GetChannelSuccessRates returns per-channel consume/error counts and success
// percentages (0-100) for the trailing window (default 24h, max 168h).
func GetChannelSuccessRates(c *gin.Context) {
	hours := model.AvailabilityDefaultHours
	if rawHours := strings.TrimSpace(c.Query("hours")); rawHours != "" {
		parsed, err := strconv.Atoi(rawHours)
		if err != nil || parsed <= 0 {
			common.ApiErrorMsg(c, "Invalid hours parameter")
			return
		}
		hours = parsed
	}
	if hours > model.AvailabilityMaxHours {
		hours = model.AvailabilityMaxHours
	}

	rawRefresh := strings.TrimSpace(c.Query("refresh"))
	forceRefresh := rawRefresh == "1" || strings.EqualFold(rawRefresh, "true")

	if !forceRefresh {
		channelSuccessRatesCacheMu.Lock()
		entry, ok := channelSuccessRatesCache[hours]
		channelSuccessRatesCacheMu.Unlock()
		if ok &&
			entry.result != nil &&
			entry.result.ErrorLogEnabled == constant.ErrorLogEnabled &&
			time.Since(entry.fetchedAt) < channelSuccessRatesCacheTTL {
			common.ApiSuccess(c, entry.result)
			return
		}
	}

	result, err := loadChannelSuccessRates(hours)
	if err != nil {
		common.ApiError(c, err)
		return
	}

	channelSuccessRatesCacheMu.Lock()
	channelSuccessRatesCache[hours] = channelSuccessRatesCacheEntry{
		result:    result,
		fetchedAt: time.Now(),
	}
	channelSuccessRatesCacheMu.Unlock()

	common.ApiSuccess(c, result)
}
