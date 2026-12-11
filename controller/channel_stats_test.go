package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetChannelSuccessRatesValidationAndCache(t *testing.T) {
	gin.SetMode(gin.TestMode)
	oldLoader := loadChannelSuccessRates
	oldErrLog := constant.ErrorLogEnabled
	resetChannelSuccessRatesCache()
	t.Cleanup(func() {
		loadChannelSuccessRates = oldLoader
		constant.ErrorLogEnabled = oldErrLog
		resetChannelSuccessRatesCache()
	})

	calls := 0
	var lastHours int
	constant.ErrorLogEnabled = true
	loadChannelSuccessRates = func(hours int) (*model.ChannelSuccessRatesResult, error) {
		calls++
		lastHours = hours
		return &model.ChannelSuccessRatesResult{
			WindowHours:     hours,
			ErrorLogEnabled: constant.ErrorLogEnabled,
			Channels: map[int]model.ChannelSuccessRate{
				7: {Success: int64(calls), Errors: 0, SuccessRate: 100},
			},
		}, nil
	}

	call := func(target string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, target, nil)
		GetChannelSuccessRates(c)
		return rec
	}

	// Rejects non-positive / malformed hours.
	bad := call("/api/channel/success_rates?hours=0")
	var badBody struct {
		Success bool `json:"success"`
	}
	require.NoError(t, json.Unmarshal(bad.Body.Bytes(), &badBody))
	assert.False(t, badBody.Success)
	assert.Equal(t, 0, calls)

	// Default window (24h) populates cache; repeat request serves cached entry.
	rec1 := call("/api/channel/success_rates")
	assert.Equal(t, http.StatusOK, rec1.Code)
	assert.Equal(t, 24, lastHours)
	_ = call("/api/channel/success_rates?hours=24")
	assert.Equal(t, 1, calls)

	// refresh=1 bypasses cache.
	_ = call("/api/channel/success_rates?hours=24&refresh=1")
	assert.Equal(t, 2, calls)

	// Toggle of ErrorLogEnabled invalidates cached entry.
	constant.ErrorLogEnabled = false
	_ = call("/api/channel/success_rates?hours=24")
	assert.Equal(t, 3, calls)

	// Hours larger than max are clamped to AvailabilityMaxHours.
	_ = call("/api/channel/success_rates?hours=999")
	assert.Equal(t, model.AvailabilityMaxHours, lastHours)
}
