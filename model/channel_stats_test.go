package model

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildChannelSuccessRates(t *testing.T) {
	result := buildChannelSuccessRates([]channelSuccessRateRow{
		{ChannelId: 0, Success: 10, Errors: 5},
		{ChannelId: 1, Success: 0, Errors: 0},
		{ChannelId: 2, Success: 19, Errors: 1, LastSuccessAt: 200, LastErrorAt: 150},
		{ChannelId: 3, Success: 0, Errors: 4, LastSuccessAt: 0, LastErrorAt: 180},
	}, 24, true, 300)

	assert.Equal(t, 24, result.WindowHours)
	assert.True(t, result.ErrorLogEnabled)
	assert.Equal(t, int64(300), result.GeneratedAt)
	require.Len(t, result.Channels, 2)
	assert.Equal(t, ChannelSuccessRate{
		Success:       19,
		Errors:        1,
		SuccessRate:   95,
		LastSuccessAt: 200,
		LastErrorAt:   150,
	}, result.Channels[2])
	assert.Equal(t, ChannelSuccessRate{
		Success:       0,
		Errors:        4,
		SuccessRate:   0,
		LastSuccessAt: 0,
		LastErrorAt:   180,
	}, result.Channels[3])
}

func TestGetChannelSuccessRatesFromSQLite(t *testing.T) {
	oldDB, oldLogDB := DB, LOG_DB
	oldType, oldLogType := common.MainDatabaseType(), common.LogDatabaseType()
	oldPath, oldMaster, oldRedis := common.SQLitePath, common.IsMasterNode, common.RedisEnabled
	oldErrLog := constant.ErrorLogEnabled

	common.SQLitePath = t.TempDir() + "/channel-stats.db"
	common.IsMasterNode = false
	common.RedisEnabled = false
	constant.ErrorLogEnabled = true
	t.Setenv("SQL_DSN", "")
	t.Setenv("LOG_SQL_DSN", "")
	require.NoError(t, InitDB())
	LOG_DB = DB
	require.NoError(t, LOG_DB.AutoMigrate(&Log{}))
	t.Cleanup(func() {
		if sqlDB, err := DB.DB(); err == nil {
			_ = sqlDB.Close()
		}
		DB, LOG_DB = oldDB, oldLogDB
		common.SetDatabaseTypes(oldType, oldLogType)
		common.SQLitePath = oldPath
		common.IsMasterNode = oldMaster
		common.RedisEnabled = oldRedis
		constant.ErrorLogEnabled = oldErrLog
	})

	now := time.Now().Unix()
	records := []Log{
		{ChannelId: 10, Type: LogTypeConsume, ModelName: "gpt-4o", CreatedAt: now - 60},
		{ChannelId: 10, Type: LogTypeConsume, ModelName: "gpt-4o", CreatedAt: now - 30},
		{ChannelId: 10, Type: LogTypeConsume, ModelName: "gpt-4o", CreatedAt: now - 20},
		{ChannelId: 10, Type: LogTypeError, ModelName: "gpt-4o", CreatedAt: now - 10},
		// Non-relay log type must be ignored.
		{ChannelId: 10, Type: LogTypeTopup, CreatedAt: now - 5},
		// Outside 1h window.
		{ChannelId: 10, Type: LogTypeError, ModelName: "gpt-4o", CreatedAt: now - 7200},
		// Unassigned channel error (channel_id = 0) must be excluded.
		{ChannelId: 0, Type: LogTypeError, ModelName: "gpt-4o", CreatedAt: now - 5},
	}
	require.NoError(t, LOG_DB.Create(&records).Error)

	res1h, err := GetChannelSuccessRates(1)
	require.NoError(t, err)
	assert.Equal(t, 1, res1h.WindowHours)
	assert.True(t, res1h.ErrorLogEnabled)
	require.Len(t, res1h.Channels, 1)
	assert.Equal(t, int64(3), res1h.Channels[10].Success)
	assert.Equal(t, int64(1), res1h.Channels[10].Errors)
	assert.InDelta(t, 75.0, res1h.Channels[10].SuccessRate, 0.001)
	assert.Equal(t, now-20, res1h.Channels[10].LastSuccessAt)
	assert.Equal(t, now-10, res1h.Channels[10].LastErrorAt)

	// Window beyond max is clamped to AvailabilityMaxHours and includes the older error.
	resMax, err := GetChannelSuccessRates(9999)
	require.NoError(t, err)
	assert.Equal(t, AvailabilityMaxHours, resMax.WindowHours)
	assert.Equal(t, int64(3), resMax.Channels[10].Success)
	assert.Equal(t, int64(2), resMax.Channels[10].Errors)
	assert.InDelta(t, 60.0, resMax.Channels[10].SuccessRate, 0.001)
}
