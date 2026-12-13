package model

import (
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/setting/operation_setting"
	"gorm.io/gorm"
)

const statsExcludeUserResolveTTL = 60 * time.Second

type resolvedExclusionUsersCache struct {
	mu        sync.Mutex
	key       string
	expiresAt time.Time
	userIDs   []int
	dbPtr     *gorm.DB
}

var statsExcludeUsersCache resolvedExclusionUsersCache

func resolveExcludedUserIDs(rule operation_setting.StatsExclusionRule) []int {
	merged := make([]int, 0, len(rule.UserIDs)+len(rule.Usernames))
	seen := make(map[int]struct{}, len(rule.UserIDs))
	for _, id := range rule.UserIDs {
		if id > 0 {
			seen[id] = struct{}{}
			merged = append(merged, id)
		}
	}
	if len(rule.Usernames) == 0 || DB == nil {
		return merged
	}

	cacheKey := strings.Join(rule.Usernames, "\x00")
	now := time.Now()

	statsExcludeUsersCache.mu.Lock()
	var resolved []int
	if statsExcludeUsersCache.dbPtr == DB &&
		statsExcludeUsersCache.key == cacheKey &&
		now.Before(statsExcludeUsersCache.expiresAt) {
		resolved = slices.Clone(statsExcludeUsersCache.userIDs)
		statsExcludeUsersCache.mu.Unlock()
	} else {
		statsExcludeUsersCache.mu.Unlock()
		var dbIDs []int
		if err := DB.Table("users").Where("username IN ?", rule.Usernames).Pluck("id", &dbIDs).Error; err == nil {
			resolved = dbIDs
			statsExcludeUsersCache.mu.Lock()
			statsExcludeUsersCache.dbPtr = DB
			statsExcludeUsersCache.key = cacheKey
			statsExcludeUsersCache.expiresAt = now.Add(statsExcludeUserResolveTTL)
			statsExcludeUsersCache.userIDs = slices.Clone(dbIDs)
			statsExcludeUsersCache.mu.Unlock()
		}
	}

	for _, id := range resolved {
		if id > 0 {
			if _, ok := seen[id]; !ok {
				seen[id] = struct{}{}
				merged = append(merged, id)
			}
		}
	}
	return merged
}

// isPositiveExplicitFilter returns true when the admin explicitly filtered for
// a positive target (e.g. "akiyo" or "ali%"), rather than empty or negated ("!akiyo").
// When an admin explicitly searches for a specific user or group, self-use
// exclusion on that dimension is skipped so direct lookups still return rows.
func isPositiveExplicitFilter(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	if strings.HasPrefix(trimmed, "!") && strings.TrimSpace(trimmed[1:]) != "" {
		return false
	}
	return true
}

func applyLogStatsExclusion(tx *gorm.DB, tablePrefix string, exclude bool, explicitUsername string, explicitGroup string) *gorm.DB {
	if !exclude {
		return tx
	}
	rule := operation_setting.GetLogSetting().StatsExclusion()
	if rule.IsEmpty() {
		return tx
	}
	if !isPositiveExplicitFilter(explicitUsername) {
		if userIDs := resolveExcludedUserIDs(rule); len(userIDs) > 0 {
			tx = tx.Where(tablePrefix+"user_id NOT IN ?", userIDs)
		}
		if len(rule.Usernames) > 0 {
			tx = tx.Where(tablePrefix+"username NOT IN ?", rule.Usernames)
		}
	}
	if !isPositiveExplicitFilter(explicitGroup) && len(rule.Groups) > 0 {
		tx = tx.Where(tablePrefix+availabilityGroupCol()+" NOT IN ?", rule.Groups)
	}
	return tx
}

func applyQuotaDataStatsExclusion(tx *gorm.DB, exclude bool, explicitUsername string) *gorm.DB {
	if !exclude {
		return tx
	}
	rule := operation_setting.GetLogSetting().StatsExclusion()
	if rule.IsEmpty() {
		return tx
	}
	if !isPositiveExplicitFilter(explicitUsername) {
		if userIDs := resolveExcludedUserIDs(rule); len(userIDs) > 0 {
			tx = tx.Where("user_id NOT IN ?", userIDs)
		}
		if len(rule.Usernames) > 0 {
			tx = tx.Where("username NOT IN ?", rule.Usernames)
		}
	}
	if len(rule.Groups) > 0 {
		tx = tx.Where("use_group NOT IN ?", rule.Groups)
	}
	return tx
}

func applyQuotaDataUsernameFilter(tx *gorm.DB, username string) *gorm.DB {
	trimmed := strings.TrimSpace(username)
	if trimmed == "" {
		return tx
	}
	negate := false
	if strings.HasPrefix(trimmed, "!") {
		if target := strings.TrimSpace(trimmed[1:]); target != "" {
			negate = true
			trimmed = target
		}
	}
	if strings.Contains(trimmed, "%") {
		if pattern, err := sanitizeLikePattern(trimmed); err == nil {
			if negate {
				return tx.Where("username NOT LIKE ? ESCAPE '!'", pattern)
			}
			return tx.Where("username LIKE ? ESCAPE '!'", pattern)
		}
	}
	if negate {
		return tx.Where("username <> ?", trimmed)
	}
	return tx.Where("username = ?", trimmed)
}
