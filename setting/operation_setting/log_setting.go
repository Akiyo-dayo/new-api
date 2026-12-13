package operation_setting

import (
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/config"
)

const (
	LogMaxRangeDaysOptionKey        = "log_setting.max_range_days"
	LogStatsExcludeDefaultOptionKey = "log_setting.stats_exclude_default"
	LogStatsExcludeUsersOptionKey   = "log_setting.stats_exclude_users"
	LogStatsExcludeGroupsOptionKey  = "log_setting.stats_exclude_groups"
)

// LogSetting limits how far regular users can reach into usage logs and
// configures self-use exclusions for site-wide statistics.
type LogSetting struct {
	// UserExportEnabled lets regular users export their own usage logs.
	// Administrators can always export.
	UserExportEnabled bool `json:"user_export_enabled"`
	// MaxRangeDays is the longest time range a user can search in their logs
	// and dashboard, and the longest range any export can cover.
	MaxRangeDays int `json:"max_range_days"`
	// StatsExcludeDefault controls whether admin log/dashboard summaries and
	// site-wide rankings exclude configured self-use accounts/groups by default.
	StatsExcludeDefault bool `json:"stats_exclude_default"`
	// StatsExcludeUsers lists comma/newline-separated usernames or user IDs
	// (e.g. "1, akiyo" or "#1") excluded from site-wide usage aggregations.
	StatsExcludeUsers string `json:"stats_exclude_users"`
	// StatsExcludeGroups lists comma/newline-separated group names excluded
	// from site-wide usage aggregations.
	StatsExcludeGroups string `json:"stats_exclude_groups"`
}

var logSetting = LogSetting{
	UserExportEnabled:   true,
	MaxRangeDays:        365,
	StatsExcludeDefault: true,
	StatsExcludeUsers:   "",
	StatsExcludeGroups:  "",
}

func init() {
	config.GlobalConfig.Register("log_setting", &logSetting)
}

func GetLogSetting() *LogSetting {
	return &logSetting
}

func (s *LogSetting) MaxRangeSeconds() int64 {
	return int64(max(s.MaxRangeDays, 1)) * 24 * 60 * 60
}

func ValidateLogMaxRangeDays(value string) error {
	days, err := strconv.Atoi(value)
	if err != nil || days < 1 {
		return common.NewMessage("The longest log time range must be at least 1 day")
	}
	return nil
}

// StatsExclusionRule holds normalized self-use exclusion targets parsed from
// LogSetting.
type StatsExclusionRule struct {
	UserIDs   []int
	Usernames []string
	Groups    []string
}

func (r StatsExclusionRule) IsEmpty() bool {
	return len(r.UserIDs) == 0 && len(r.Usernames) == 0 && len(r.Groups) == 0
}

func (r StatsExclusionRule) CacheKey() string {
	if r.IsEmpty() {
		return "none"
	}
	var b strings.Builder
	b.WriteString("uid:")
	for i, id := range r.UserIDs {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Itoa(id))
	}
	b.WriteString("|user:")
	b.WriteString(strings.Join(r.Usernames, ","))
	b.WriteString("|grp:")
	b.WriteString(strings.Join(r.Groups, ","))
	return b.String()
}

func splitStatsExclusionTokens(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		switch r {
		case ',', ';', '，', '；', '\n', '\r':
			return true
		default:
			return false
		}
	})
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		trimmed := strings.TrimSpace(field)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// ParseStatsExclusion parses comma/semicolon/newline-separated user tokens
// (user IDs like "1" / "#1" or usernames like "akiyo") and group names.
func ParseStatsExclusion(usersRaw, groupsRaw string) StatsExclusionRule {
	var rule StatsExclusionRule
	seenIDs := make(map[int]struct{})
	seenUsers := make(map[string]struct{})
	for _, token := range splitStatsExclusionTokens(usersRaw) {
		if strings.HasPrefix(token, "#") {
			if id, err := strconv.Atoi(strings.TrimSpace(token[1:])); err == nil && id > 0 {
				if _, ok := seenIDs[id]; !ok {
					seenIDs[id] = struct{}{}
					rule.UserIDs = append(rule.UserIDs, id)
				}
				continue
			}
		}
		if id, err := strconv.Atoi(token); err == nil && id > 0 {
			if _, ok := seenIDs[id]; !ok {
				seenIDs[id] = struct{}{}
				rule.UserIDs = append(rule.UserIDs, id)
			}
			continue
		}
		if _, ok := seenUsers[token]; !ok {
			seenUsers[token] = struct{}{}
			rule.Usernames = append(rule.Usernames, token)
		}
	}

	seenGroups := make(map[string]struct{})
	for _, grp := range splitStatsExclusionTokens(groupsRaw) {
		if _, ok := seenGroups[grp]; !ok {
			seenGroups[grp] = struct{}{}
			rule.Groups = append(rule.Groups, grp)
		}
	}

	slices.Sort(rule.UserIDs)
	slices.Sort(rule.Usernames)
	slices.Sort(rule.Groups)
	return rule
}

func (s *LogSetting) StatsExclusion() StatsExclusionRule {
	if s == nil {
		return StatsExclusionRule{}
	}
	return ParseStatsExclusion(s.StatsExcludeUsers, s.StatsExcludeGroups)
}

func (s *LogSetting) HasStatsExclusions() bool {
	return !s.StatsExclusion().IsEmpty()
}

func (s *LogSetting) ActiveStatsExclusion() StatsExclusionRule {
	if s == nil || !s.StatsExcludeDefault {
		return StatsExclusionRule{}
	}
	return s.StatsExclusion()
}
