package controller

import (
	"net/http"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
)

func GetGroups(c *gin.Context) {
	groupNames := make([]string, 0)
	for groupName := range ratio_setting.GetGroupRatioCopy() {
		groupNames = append(groupNames, groupName)
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    groupNames,
	})
}

func GetUserGroups(c *gin.Context) {
	usableGroups := make(map[string]map[string]any)
	userGroup := ""
	var userSetting dto.UserSetting
	// /api/user/groups is public, so anonymous requests have no user id and use the public groups
	if userId := c.GetInt("id"); userId > 0 {
		userGroup, _ = model.GetUserGroup(userId, false)
		userSetting = service.GetContextUserSetting(c)
	}
	userUsableGroups := service.GetUserUsableGroupsWithSetting(userGroup, userSetting)
	groupRatioCopy := ratio_setting.GetGroupRatioCopy()
	for groupName, desc := range userUsableGroups {
		if groupName == "auto" {
			continue
		}
		if _, hasGlobal := groupRatioCopy[groupName]; !hasGlobal && !service.GroupHasConfiguredRatioWithSetting(userGroup, groupName, userSetting) {
			continue
		}
		usableGroups[groupName] = map[string]any{
			"ratio": service.GetUserGroupRatioWithSetting(userGroup, groupName, userSetting),
			"desc":  desc,
		}
	}
	if _, ok := userUsableGroups["auto"]; ok {
		usableGroups["auto"] = map[string]any{
			"ratio": "auto",
			"desc":  setting.GetUsableGroupDescription("auto"),
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    usableGroups,
	})
}
