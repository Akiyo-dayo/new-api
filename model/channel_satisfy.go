package model

import (
	"cmp"
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

func IsChannelEnabledForGroupModel(group string, modelName string, channelID int) bool {
	if group == "" || modelName == "" || channelID <= 0 {
		return false
	}
	if !common.MemoryCacheEnabled {
		return isChannelEnabledForGroupModelDB(group, modelName, channelID)
	}

	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	if group2model2channels == nil {
		return false
	}

	if isChannelIDInList(group2model2channels[group][modelName], channelID) {
		return true
	}
	normalized := ratio_setting.RoutingMatchModelName(modelName)
	if normalized != "" && normalized != modelName {
		return isChannelIDInList(group2model2channels[group][normalized], channelID)
	}
	return false
}

func IsChannelEnabledForAnyGroupModel(groups []string, modelName string, channelID int) bool {
	if len(groups) == 0 {
		return false
	}
	for _, g := range groups {
		if IsChannelEnabledForGroupModel(g, modelName, channelID) {
			return true
		}
	}
	return false
}

func isChannelEnabledForGroupModelDB(group string, modelName string, channelID int) bool {
	var count int64
	err := DB.Model(&Ability{}).
		Where(commonGroupCol+" = ? and model = ? and channel_id = ? and enabled = ?", group, modelName, channelID, true).
		Count(&count).Error
	if err == nil && count > 0 {
		return true
	}
	normalized := ratio_setting.RoutingMatchModelName(modelName)
	if normalized == "" || normalized == modelName {
		return false
	}
	count = 0
	err = DB.Model(&Ability{}).
		Where(commonGroupCol+" = ? and model = ? and channel_id = ? and enabled = ?", group, normalized, channelID, true).
		Count(&count).Error
	return err == nil && count > 0
}

func isChannelIDInList(list []int, channelID int) bool {
	return slices.Contains(list, channelID)
}

// GetEnabledChannelsForGroupModel returns all enabled channels that serve
// (group, modelName), falling back to the normalized routing model name when no
// channel matches the exact name (matching GetRandomSatisfiedChannel).
// The returned slice is deduplicated and ordered deterministically by
// priority DESC, weight DESC, id ASC.
func GetEnabledChannelsForGroupModel(group string, modelName string) ([]*Channel, error) {
	if group == "" || modelName == "" {
		return nil, nil
	}
	if !common.MemoryCacheEnabled {
		return getEnabledChannelsForGroupModelDB(group, modelName)
	}

	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	if group2model2channels == nil {
		return nil, nil
	}

	ids := group2model2channels[group][modelName]
	if len(ids) == 0 {
		if normalized := ratio_setting.RoutingMatchModelName(modelName); normalized != "" && normalized != modelName {
			ids = group2model2channels[group][normalized]
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}

	seen := make(map[int]struct{}, len(ids))
	channels := make([]*Channel, 0, len(ids))
	for _, id := range ids {
		if _, dup := seen[id]; dup {
			continue
		}
		ch, ok := channelsIDM[id]
		if !ok || ch == nil || ch.Status != common.ChannelStatusEnabled {
			continue
		}
		seen[id] = struct{}{}
		channels = append(channels, ch)
	}
	sortChannelsForProbe(channels)
	return channels, nil
}

func getEnabledChannelsForGroupModelDB(group string, modelName string) ([]*Channel, error) {
	var abilities []Ability
	err := DB.Where(commonGroupCol+" = ? and model = ? and enabled = ?", group, modelName, true).
		Order("priority DESC, weight DESC").
		Find(&abilities).Error
	if err != nil {
		return nil, err
	}
	if len(abilities) == 0 {
		if normalized := ratio_setting.RoutingMatchModelName(modelName); normalized != "" && normalized != modelName {
			err = DB.Where(commonGroupCol+" = ? and model = ? and enabled = ?", group, normalized, true).
				Order("priority DESC, weight DESC").
				Find(&abilities).Error
			if err != nil {
				return nil, err
			}
		}
	}
	if len(abilities) == 0 {
		return nil, nil
	}

	channelIDs := make([]int, 0, len(abilities))
	seen := make(map[int]struct{}, len(abilities))
	for _, ability := range abilities {
		if _, dup := seen[ability.ChannelId]; dup {
			continue
		}
		seen[ability.ChannelId] = struct{}{}
		channelIDs = append(channelIDs, ability.ChannelId)
	}

	var channels []*Channel
	if err := DB.Where("id IN ? and status = ?", channelIDs, common.ChannelStatusEnabled).Find(&channels).Error; err != nil {
		return nil, err
	}
	sortChannelsForProbe(channels)
	return channels, nil
}

func sortChannelsForProbe(channels []*Channel) {
	slices.SortFunc(channels, func(a, b *Channel) int {
		if c := cmp.Compare(b.GetPriority(), a.GetPriority()); c != 0 {
			return c
		}
		if c := cmp.Compare(b.GetWeight(), a.GetWeight()); c != 0 {
			return c
		}
		return cmp.Compare(a.Id, b.Id)
	})
}
