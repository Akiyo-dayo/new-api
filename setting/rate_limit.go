package setting

import (
	"fmt"
	"math"
	"sync"

	"github.com/QuantumNous/new-api/common"
)

// maxRateLimitDurationSeconds is the largest window the count cap is computed
// against (24h). Token-bucket capacity is count*duration; this keeps that
// product inside int64 when the window is at most a day.
const maxRateLimitDurationSeconds = 24 * 60 * 60

// maxModelRequestRateLimitCount is math.MaxInt64 / maxRateLimitDurationSeconds.
// It is the largest count that cannot overflow int64(count)*duration for a
// window of at most 24 hours.
const maxModelRequestRateLimitCount int64 = math.MaxInt64 / maxRateLimitDurationSeconds

var ModelRequestRateLimitEnabled = false
var ModelRequestRateLimitDurationMinutes = 1
var ModelRequestRateLimitCount = 0
var ModelRequestRateLimitSuccessCount = 1000
var ModelRequestRateLimitGroup = map[string][2]int{}
var ModelRequestRateLimitMutex sync.RWMutex

func ModelRequestRateLimitGroup2JSONString() string {
	ModelRequestRateLimitMutex.RLock()
	defer ModelRequestRateLimitMutex.RUnlock()

	jsonBytes, err := common.Marshal(ModelRequestRateLimitGroup)
	if err != nil {
		common.SysLog(common.LogText("error marshalling model ratio: %s", err.Error()))
	}
	return string(jsonBytes)
}

// UpdateModelRequestRateLimitGroupByJSONString 替换分组限流配置。
//
// 必须持写锁，而且必须先解析到局部 map 再整体替换。原来这里拿的是 RLock，而 RLock 是
// 共享锁：GetGroupRateLimit 同样只拿 RLock 就去读这张 map，两者可以同时持有，于是
// 「在读锁下重建 map」和「读 map」并发发生 —— Go 运行时对此的反应是 fatal error:
// concurrent map read and map write，进程直接死，recover 拦不住。
//
// 触发不需要管理员操作：model.SyncOptions 默认每 60 秒把 options 表整个重放一遍，
// 每一轮都会无条件调到这里；读侧则有每次中继请求和公开的 /api/pricing（按可见分组
// 循环读 N 次）。
//
// 先解析后替换还顺带修掉第二个问题：原写法先把 map 清空再 unmarshal，JSON 损坏时
// 会留下一张空表，等于静默地把所有分组限流降级成全局限流。
func UpdateModelRequestRateLimitGroupByJSONString(jsonStr string) error {
	updated := make(map[string][2]int)
	if err := common.Unmarshal([]byte(jsonStr), &updated); err != nil {
		return err
	}

	ModelRequestRateLimitMutex.Lock()
	defer ModelRequestRateLimitMutex.Unlock()

	ModelRequestRateLimitGroup = updated
	return nil
}

func GetGroupRateLimit(group string) (totalCount, successCount int, found bool) {
	ModelRequestRateLimitMutex.RLock()
	defer ModelRequestRateLimitMutex.RUnlock()

	if ModelRequestRateLimitGroup == nil {
		return 0, 0, false
	}

	limits, found := ModelRequestRateLimitGroup[group]
	if !found {
		return 0, 0, false
	}
	return limits[0], limits[1], true
}

// RPM 限流（每分钟请求数）和上面的「N 分钟窗口 总数/成功数」是两套互不干扰的机制：
// 旧机制只认 ModelRequestRateLimitEnabled 这个开关；RPM 限流没有开关，配了数就生效，
// 全部留空 / 填 0 就等于没有。
//
// 生效值的优先级：用户单独设置 > 分组设置 > 全局默认。0 表示不限。
// 计数按「规则 + 用户」分开算：同一个用户在分组 A 的计数不会占用分组 B 的额度。

// MaxModelRequestRPM 是单条 RPM 规则允许的上限，防止误填一个天文数字。
const MaxModelRequestRPM = 1000000

var ModelRequestRPMDefault = 0
var ModelRequestRPMGroup = map[string]int{}
var modelRequestRPMMutex sync.RWMutex

func ModelRequestRPMGroup2JSONString() string {
	modelRequestRPMMutex.RLock()
	defer modelRequestRPMMutex.RUnlock()

	jsonBytes, err := common.Marshal(ModelRequestRPMGroup)
	if err != nil {
		common.SysLog(common.LogText("error marshalling model request RPM groups: %s", err.Error()))
	}
	return string(jsonBytes)
}

// UpdateModelRequestRPMGroupByJSONString 和分组窗口限流一样：先解析到局部 map，
// 再持写锁整体替换；JSON 坏了就保留上一份。
func UpdateModelRequestRPMGroupByJSONString(jsonStr string) error {
	updated := make(map[string]int)
	if err := common.Unmarshal([]byte(jsonStr), &updated); err != nil {
		return err
	}

	modelRequestRPMMutex.Lock()
	defer modelRequestRPMMutex.Unlock()

	ModelRequestRPMGroup = updated
	return nil
}

func CheckModelRequestRPMGroup(jsonStr string) error {
	groups := make(map[string]int)
	if err := common.Unmarshal([]byte(jsonStr), &groups); err != nil {
		return err
	}
	for group, rpm := range groups {
		if err := CheckModelRequestRPM(rpm); err != nil {
			return fmt.Errorf("group %s: %w", group, err)
		}
	}
	return nil
}

func CheckModelRequestRPM(rpm int) error {
	if rpm < 0 || rpm > MaxModelRequestRPM {
		return fmt.Errorf("RPM must be between 0 and %d, got %d", MaxModelRequestRPM, rpm)
	}
	return nil
}

// RPMRule 是一次请求实际命中的 RPM 规则。Limit 为 0 表示不限。
// Scope 区分计数桶："user"、"group:<分组>"、"default"。
type RPMRule struct {
	Limit int
	Scope string
}

// ResolveModelRequestRPM 按「用户单独设置 > 分组设置 > 全局默认」挑出生效的 RPM 规则。
// userRPM 为 nil 表示该用户没有单独设置。
func ResolveModelRequestRPM(userRPM *int, group string) RPMRule {
	if userRPM != nil {
		return RPMRule{Limit: *userRPM, Scope: "user"}
	}

	modelRequestRPMMutex.RLock()
	rpm, found := ModelRequestRPMGroup[group]
	modelRequestRPMMutex.RUnlock()
	if found {
		return RPMRule{Limit: rpm, Scope: "group:" + group}
	}
	return RPMRule{Limit: ModelRequestRPMDefault, Scope: "default"}
}

func CheckModelRequestRateLimitGroup(jsonStr string) error {
	checkModelRequestRateLimitGroup := make(map[string][2]int)
	err := common.Unmarshal([]byte(jsonStr), &checkModelRequestRateLimitGroup)
	if err != nil {
		return err
	}
	for group, limits := range checkModelRequestRateLimitGroup {
		if limits[0] < 0 || limits[1] < 1 {
			return fmt.Errorf("group %s has negative rate limit values: [%d, %d]", group, limits[0], limits[1])
		}
		if int64(limits[0]) > maxModelRequestRateLimitCount || int64(limits[1]) > maxModelRequestRateLimitCount {
			return fmt.Errorf("group %s [%d, %d] exceeds max rate limit %d", group, limits[0], limits[1], maxModelRequestRateLimitCount)
		}
	}

	return nil
}
