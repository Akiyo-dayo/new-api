package model

import (
	"time"

	"github.com/QuantumNous/new-api/constant"
)

// ChannelSuccessRate holds consume/error log totals and success percentage (0-100)
// for a single channel over the requested lookback window.
type ChannelSuccessRate struct {
	Success       int64   `json:"success"`
	Errors        int64   `json:"errors"`
	SuccessRate   float64 `json:"success_rate"`
	LastSuccessAt int64   `json:"last_success_at"`
	LastErrorAt   int64   `json:"last_error_at"`
}

// ChannelSuccessRatesResult is the aggregated per-channel success-rate payload
// for the admin channels table and cards.
type ChannelSuccessRatesResult struct {
	WindowHours     int                        `json:"window_hours"`
	ErrorLogEnabled bool                       `json:"error_log_enabled"`
	GeneratedAt     int64                      `json:"generated_at"`
	Channels        map[int]ChannelSuccessRate `json:"channels"`
}

type channelSuccessRateRow struct {
	ChannelId     int   `gorm:"column:channel_id"`
	Success       int64 `gorm:"column:success"`
	Errors        int64 `gorm:"column:errors"`
	LastSuccessAt int64 `gorm:"column:last_success_at"`
	LastErrorAt   int64 `gorm:"column:last_error_at"`
}

// GetChannelSuccessRates aggregates per-channel consume (success) and error logs
// from LOG_DB within the trailing hour window (clamped to 1..AvailabilityMaxHours).
func GetChannelSuccessRates(hours int) (*ChannelSuccessRatesResult, error) {
	if hours <= 0 {
		hours = AvailabilityDefaultHours
	}
	if hours > AvailabilityMaxHours {
		hours = AvailabilityMaxHours
	}
	now := time.Now().Unix()
	since := now - int64(hours)*3600

	const aggregateSQL = "SELECT channel_id, " +
		"SUM(CASE WHEN type = ? THEN 1 ELSE 0 END) AS success, " +
		"SUM(CASE WHEN type = ? THEN 1 ELSE 0 END) AS errors, " +
		"COALESCE(MAX(CASE WHEN type = ? THEN created_at END), 0) AS last_success_at, " +
		"COALESCE(MAX(CASE WHEN type = ? THEN created_at END), 0) AS last_error_at " +
		"FROM logs WHERE type IN (?, ?) AND created_at >= ? AND channel_id > 0 " +
		"GROUP BY channel_id"

	var rows []channelSuccessRateRow
	if err := LOG_DB.Raw(
		aggregateSQL,
		LogTypeConsume,
		LogTypeError,
		LogTypeConsume,
		LogTypeError,
		LogTypeConsume,
		LogTypeError,
		since,
	).Scan(&rows).Error; err != nil {
		return nil, err
	}

	result := buildChannelSuccessRates(rows, hours, constant.ErrorLogEnabled, now)
	return &result, nil
}

func buildChannelSuccessRates(
	rows []channelSuccessRateRow,
	hours int,
	errorLogEnabled bool,
	generatedAt int64,
) ChannelSuccessRatesResult {
	channels := make(map[int]ChannelSuccessRate, len(rows))
	for _, row := range rows {
		if row.ChannelId <= 0 {
			continue
		}
		total := row.Success + row.Errors
		if total <= 0 {
			continue
		}
		channels[row.ChannelId] = ChannelSuccessRate{
			Success:       row.Success,
			Errors:        row.Errors,
			SuccessRate:   float64(row.Success) * 100 / float64(total),
			LastSuccessAt: row.LastSuccessAt,
			LastErrorAt:   row.LastErrorAt,
		}
	}
	return ChannelSuccessRatesResult{
		WindowHours:     hours,
		ErrorLogEnabled: errorLogEnabled,
		GeneratedAt:     generatedAt,
		Channels:        channels,
	}
}
