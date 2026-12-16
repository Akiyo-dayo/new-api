package model

import (
	"encoding/json"
	"fmt"
	"sync"

	"gorm.io/gorm/clause"
)

const botOpsSettingsOptionKey = "bot_ops.settings"

// BotOpsSettings holds global configuration for the Bot Audit Console & Bot Ops module.
type BotOpsSettings struct {
	Enabled                bool  `json:"enabled"`
	MaxSingleAdminQuota    int64 `json:"max_single_admin_quota"`     // Default ¥10,000 = 5,000,000,000 quota
	GlobalDailyDropQuota   int64 `json:"global_daily_drop_quota"`    // Default ¥100 = 50,000,000 quota
	DropMinQuota           int64 `json:"drop_min_quota"`             // Default ¥0.10 = 50,000 quota
	DropMaxQuota           int64 `json:"drop_max_quota"`             // Default ¥2.00 = 1,000,000 quota
	DropUserDailyMaxCount  int   `json:"drop_user_daily_max_count"`  // Default 1
	DropUserCooldownSec    int64 `json:"drop_user_cooldown_sec"`     // Default 3600s
	DropGroupCooldownSec   int64 `json:"drop_group_cooldown_sec"`    // Default 300s
	GroupCheckinFollowSite bool  `json:"group_checkin_follow_site"`  // Default false (independent Bot ¥ range)
	GroupCheckinMinQuota   int64 `json:"group_checkin_min_quota"`    // Default ¥0.10 = 50,000 quota
	GroupCheckinMaxQuota   int64 `json:"group_checkin_max_quota"`    // Default ¥1.00 = 500,000 quota
	RebindCooldownDays     int   `json:"rebind_cooldown_days"`       // Default 7 days
	BindTokenTTLSeconds    int   `json:"bind_token_ttl_seconds"`     // Default 600s (10 min)
}

func DefaultBotOpsSettings() BotOpsSettings {
	return BotOpsSettings{
		Enabled:                true,
		MaxSingleAdminQuota:    5_000_000_000, // ¥10,000 at 500,000 quota/unit
		GlobalDailyDropQuota:   50_000_000,    // ¥100/day
		DropMinQuota:           50_000,        // ¥0.10
		DropMaxQuota:           1_000_000,     // ¥2.00
		DropUserDailyMaxCount:  1,
		DropUserCooldownSec:    3600,
		DropGroupCooldownSec:   300,
		GroupCheckinFollowSite: false,
		GroupCheckinMinQuota:   50_000,  // ¥0.10
		GroupCheckinMaxQuota:   500_000, // ¥1.00
		RebindCooldownDays:     7,
		BindTokenTTLSeconds:    600,
	}
}

var (
	botOpsSettingsMu     sync.RWMutex
	botOpsSettingsCache  *BotOpsSettings
)

func InvalidateBotOpsSettingsCache() {
	botOpsSettingsMu.Lock()
	botOpsSettingsCache = nil
	botOpsSettingsMu.Unlock()
}

// GetBotOpsSettings returns the current persisted settings or defaults.
func GetBotOpsSettings() BotOpsSettings {
	botOpsSettingsMu.RLock()
	if botOpsSettingsCache != nil {
		cp := *botOpsSettingsCache
		botOpsSettingsMu.RUnlock()
		return cp
	}
	botOpsSettingsMu.RUnlock()

	cfg := DefaultBotOpsSettings()
	if DB != nil {
		var opt Option
		if err := DB.Where(&Option{Key: botOpsSettingsOptionKey}).First(&opt).Error; err == nil && opt.Value != "" {
			_ = json.Unmarshal([]byte(opt.Value), &cfg)
		}
	}
	normalizeBotOpsSettings(&cfg)

	botOpsSettingsMu.Lock()
	cp := cfg
	botOpsSettingsCache = &cp
	botOpsSettingsMu.Unlock()
	return cfg
}

func normalizeBotOpsSettings(cfg *BotOpsSettings) {
	if cfg.MaxSingleAdminQuota <= 0 {
		cfg.MaxSingleAdminQuota = 5_000_000_000
	}
	if cfg.GlobalDailyDropQuota < 0 {
		cfg.GlobalDailyDropQuota = 0
	}
	if cfg.DropMinQuota < 1 {
		cfg.DropMinQuota = 1
	}
	if cfg.DropMaxQuota < cfg.DropMinQuota {
		cfg.DropMaxQuota = cfg.DropMinQuota
	}
	if cfg.DropUserDailyMaxCount < 1 {
		cfg.DropUserDailyMaxCount = 1
	}
	if cfg.DropUserCooldownSec < 0 {
		cfg.DropUserCooldownSec = 0
	}
	if cfg.DropGroupCooldownSec < 0 {
		cfg.DropGroupCooldownSec = 0
	}
	if cfg.GroupCheckinMinQuota < 0 {
		cfg.GroupCheckinMinQuota = 0
	}
	if cfg.GroupCheckinMaxQuota < cfg.GroupCheckinMinQuota {
		cfg.GroupCheckinMaxQuota = cfg.GroupCheckinMinQuota
	}
	if cfg.RebindCooldownDays < 0 {
		cfg.RebindCooldownDays = 0
	}
	if cfg.BindTokenTTLSeconds < 60 {
		cfg.BindTokenTTLSeconds = 60
	}
	if cfg.BindTokenTTLSeconds > 3600 {
		cfg.BindTokenTTLSeconds = 3600
	}
}

// SaveBotOpsSettings validates and persists BotOpsSettings to the options table.
func SaveBotOpsSettings(cfg BotOpsSettings) (BotOpsSettings, error) {
	if cfg.MaxSingleAdminQuota <= 0 {
		return cfg, fmt.Errorf("%w: max_single_admin_quota must be positive", ErrBotInvalidInput)
	}
	if cfg.DropMinQuota <= 0 || cfg.DropMaxQuota < cfg.DropMinQuota {
		return cfg, fmt.Errorf("%w: drop_max_quota must be >= drop_min_quota > 0", ErrBotInvalidInput)
	}
	if cfg.GroupCheckinMinQuota < 0 || cfg.GroupCheckinMaxQuota < cfg.GroupCheckinMinQuota {
		return cfg, fmt.Errorf("%w: group_checkin_max_quota must be >= group_checkin_min_quota", ErrBotInvalidInput)
	}
	if cfg.DropUserDailyMaxCount < 1 {
		return cfg, fmt.Errorf("%w: drop_user_daily_max_count must be >= 1", ErrBotInvalidInput)
	}
	if cfg.BindTokenTTLSeconds < 60 || cfg.BindTokenTTLSeconds > 3600 {
		return cfg, fmt.Errorf("%w: bind_token_ttl_seconds must be between 60 and 3600", ErrBotInvalidInput)
	}
	if cfg.RebindCooldownDays < 0 || cfg.RebindCooldownDays > 365 {
		return cfg, fmt.Errorf("%w: rebind_cooldown_days must be between 0 and 365", ErrBotInvalidInput)
	}

	raw, err := json.Marshal(cfg)
	if err != nil {
		return cfg, err
	}
	opt := Option{
		Key:   botOpsSettingsOptionKey,
		Value: string(raw),
	}
	if err := DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value"}),
	}).Create(&opt).Error; err != nil {
		return cfg, err
	}

	botOpsSettingsMu.Lock()
	cp := cfg
	botOpsSettingsCache = &cp
	botOpsSettingsMu.Unlock()
	return cfg, nil
}
