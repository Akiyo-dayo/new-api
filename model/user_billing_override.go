package model

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"gorm.io/gorm"
)

const (
	MaxUserBillingOverrideValue     = 1_000_000
	MaxUserBillingOverrideNoteRunes = 255
)

// ValidateAndNormalizeUserBillingOverride validates and normalizes an incoming
// UserBillingOverride from an admin update request.
//
// When raw is nil, it returns (nil, nil) so callers distinguish an omitted
// field from an explicit empty object `{}` (which returns a non-nil empty
// struct whose .IsEmpty() is true, signaling EditWithTx to clear the override).
func ValidateAndNormalizeUserBillingOverride(raw *dto.UserBillingOverride) (*dto.UserBillingOverride, error) {
	if raw == nil {
		return nil, nil
	}

	trimmedNote := strings.TrimSpace(raw.Note)
	if utf8.RuneCountInString(trimmedNote) > MaxUserBillingOverrideNoteRunes {
		return nil, fmt.Errorf("billing_override note must not exceed %d characters", MaxUserBillingOverrideNoteRunes)
	}
	if raw.ExpiresAt < 0 {
		return nil, fmt.Errorf("billing_override expires_at cannot be negative")
	}

	normalized := &dto.UserBillingOverride{}

	if len(raw.ExtraUsableGroups) > 0 {
		seenGroups := make(map[string]struct{}, len(raw.ExtraUsableGroups))
		extraGroups := make([]string, 0, len(raw.ExtraUsableGroups))
		for _, g := range raw.ExtraUsableGroups {
			trimmed := strings.TrimSpace(g)
			if trimmed == "" {
				continue
			}
			if _, exists := seenGroups[trimmed]; exists {
				continue
			}
			seenGroups[trimmed] = struct{}{}
			extraGroups = append(extraGroups, trimmed)
		}
		if len(extraGroups) > 0 {
			sort.Strings(extraGroups)
			normalized.ExtraUsableGroups = extraGroups
		}
	}

	if len(raw.GroupRatios) > 0 {
		groupRatios := make(map[string]float64, len(raw.GroupRatios))
		for rawGroup, ratio := range raw.GroupRatios {
			group := strings.TrimSpace(rawGroup)
			if group == "" {
				return nil, fmt.Errorf("group_ratios contains an empty group name")
			}
			if _, dup := groupRatios[group]; dup {
				return nil, fmt.Errorf("duplicate group name %q in group_ratios", group)
			}
			if err := validateBillingOverrideNumber(ratio); err != nil {
				return nil, fmt.Errorf("invalid ratio for group %q: %w", group, err)
			}
			groupRatios[group] = ratio
		}
		if len(groupRatios) > 0 {
			normalized.GroupRatios = groupRatios
		}
	}

	if len(raw.ModelOverrides) > 0 {
		modelOverrides := make(map[string]dto.UserModelBillingOverride, len(raw.ModelOverrides))
		for rawModel, ov := range raw.ModelOverrides {
			modelName := strings.TrimSpace(rawModel)
			if modelName == "" {
				return nil, fmt.Errorf("model_overrides contains an empty model name")
			}
			if _, dup := modelOverrides[modelName]; dup {
				return nil, fmt.Errorf("duplicate model name %q in model_overrides", modelName)
			}
			mode := strings.TrimSpace(ov.Mode)
			switch mode {
			case dto.UserModelOverrideFixedPrice, dto.UserModelOverrideMultiplier:
				if err := validateBillingOverrideNumber(ov.Value); err != nil {
					return nil, fmt.Errorf("invalid %s value for model %q: %w", mode, modelName, err)
				}
				modelOverrides[modelName] = dto.UserModelBillingOverride{
					Mode:  mode,
					Value: ov.Value,
				}
			case dto.UserModelOverrideExpr:
				exprStr := strings.TrimSpace(ov.Expr)
				if exprStr == "" {
					return nil, fmt.Errorf("billing expression for model %q cannot be empty", modelName)
				}
				if err := billing_setting.SmokeTestExpr(exprStr); err != nil {
					return nil, fmt.Errorf("invalid billing expression for model %q: %w", modelName, err)
				}
				modelOverrides[modelName] = dto.UserModelBillingOverride{
					Mode:             mode,
					Expr:             exprStr,
					IgnoreGroupRatio: ov.IgnoreGroupRatio,
				}
			default:
				return nil, fmt.Errorf("invalid override mode %q for model %q", ov.Mode, modelName)
			}
		}
		if len(modelOverrides) > 0 {
			normalized.ModelOverrides = modelOverrides
		}
	}

	if !normalized.IsEmpty() {
		normalized.Note = trimmedNote
		normalized.ExpiresAt = raw.ExpiresAt
	}

	return normalized, nil
}

func validateBillingOverrideNumber(v float64) error {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fmt.Errorf("value must be a finite number")
	}
	if v < 0 {
		return fmt.Errorf("value cannot be negative")
	}
	if v > MaxUserBillingOverrideValue {
		return fmt.Errorf("value must not exceed %d", MaxUserBillingOverrideValue)
	}
	return nil
}

func SanitizeUserSettingForSelf(rawSetting string) string {
	return dto.SanitizeUserSettingForSelf(rawSetting)
}

const hasBillingOverrideSQLPredicate = "(COALESCE(setting, '') LIKE ? OR COALESCE(setting, '') LIKE ? OR COALESCE(setting, '') LIKE ? OR COALESCE(setting, '') LIKE ?) AND COALESCE(setting, '') NOT LIKE ? AND COALESCE(setting, '') NOT LIKE ? AND COALESCE(setting, '') NOT LIKE ? AND COALESCE(setting, '') NOT LIKE ?"

func hasBillingOverrideSQLArgs() []any {
	return []any{
		`{"billing_override":{%`,
		`%,"billing_override":{%`,
		`{"billing_override": {%`,
		`%,"billing_override": {%`,
		`{"billing_override":{}%`,
		`%,"billing_override":{}%`,
		`{"billing_override": {}%`,
		`%,"billing_override": {}%`,
	}
}

func applyHasBillingOverrideFilter(query *gorm.DB) *gorm.DB {
	return query.Where(hasBillingOverrideSQLPredicate, hasBillingOverrideSQLArgs()...)
}

func quotedUserGroupColumn() string {
	if commonGroupCol != "" {
		return commonGroupCol
	}
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		return `"group"`
	}
	return "`group`"
}

// GetSpecialPricingUsers returns all non-deleted users that have either a stored
// personal billing_override in users.setting or a non-default user group.
func GetSpecialPricingUsers() ([]*User, error) {
	grpCol := quotedUserGroupColumn()
	args := append(hasBillingOverrideSQLArgs(), "default")
	var users []*User
	err := DB.Model(&User{}).
		Where("deleted_at IS NULL").
		Where(
			"("+hasBillingOverrideSQLPredicate+") OR ("+grpCol+" IS NOT NULL AND "+grpCol+" <> '' AND "+grpCol+" <> ?)",
			args...,
		).
		Omit("password", "access_token").
		Order("used_quota DESC, id ASC").
		Find(&users).Error
	if err != nil {
		return nil, err
	}
	return users, nil
}
