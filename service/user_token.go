package service

import (
	"fmt"
	"strings"
	"time"

	"github.com/lejianwen/rustdesk-api/v2/model"
	"gorm.io/gorm"
)

// tokenSource 归一化登录来源。网页后台与客户端必须分开计数：
// 网页后台同用户只留最新一个，客户端按设备 UUID 每台各留最新一个。
func tokenSource(client string) string {
	switch strings.TrimSpace(client) {
	case model.LoginLogClientWebAdmin:
		return model.LoginLogClientWebAdmin
	case model.LoginLogClientWeb:
		return model.LoginLogClientWeb
	case model.LoginLogClientApp:
		return model.LoginLogClientApp
	case "":
		return model.LoginLogClientApp
	default:
		return strings.TrimSpace(client)
	}
}

func isLegacyWebToken(ut *model.UserToken) bool {
	return ut.Source == "" && ut.DeviceUuid == "" && ut.DeviceId == ""
}

func isWebToken(ut *model.UserToken) bool {
	return ut.Source == model.LoginLogClientWebAdmin || isLegacyWebToken(ut)
}

// deleteReplacedTokens 删除本次登录要替换的旧 token。
// 网页登录只删旧网页 token，绝不碰客户端；客户端重登录只删同一设备旧 token。
func deleteReplacedTokens(tx *gorm.DB, userId uint, source, deviceUuid, deviceId string) error {
	if source == model.LoginLogClientWebAdmin {
		return tx.Where(
			"user_id = ? AND (source = ? OR (source = '' AND device_uuid = '' AND device_id = ''))",
			userId, model.LoginLogClientWebAdmin,
		).Delete(&model.UserToken{}).Error
	}
	if deviceUuid != "" {
		return tx.Where(
			"user_id = ? AND device_uuid = ? AND source <> ?",
			userId, deviceUuid, model.LoginLogClientWebAdmin,
		).Delete(&model.UserToken{}).Error
	}
	if deviceId != "" {
		return tx.Where(
			"user_id = ? AND device_id = ? AND source <> ?",
			userId, deviceId, model.LoginLogClientWebAdmin,
		).Delete(&model.UserToken{}).Error
	}
	return nil
}

func tokenDedupeKey(ut *model.UserToken) string {
	if isWebToken(ut) {
		return fmt.Sprintf("%d:webadmin", ut.UserId)
	}
	if ut.DeviceUuid != "" {
		return fmt.Sprintf("%d:uuid:%s", ut.UserId, ut.DeviceUuid)
	}
	if ut.DeviceId != "" {
		return fmt.Sprintf("%d:device:%s", ut.UserId, ut.DeviceId)
	}
	return fmt.Sprintf("%d:token:%d", ut.UserId, ut.Id)
}

// tokenUserUsable 用户当前是否可用。已删除、禁用、账号到期的用户 token
// 按用户要求保留在库里不删，只是不在 token 页面显示。
func tokenUserUsable(u *model.User, now time.Time) bool {
	if u == nil || u.Status != model.COMMON_STATUS_ENABLE {
		return false
	}
	if AllService != nil && AllService.CardService.IsExpired(u, now) {
		return false
	}
	return true
}

func loadUsersById() map[uint]*model.User {
	var users []model.User
	DB.Find(&users)
	userById := make(map[uint]*model.User, len(users))
	for i := range users {
		userById[users[i].Id] = &users[i]
	}
	return userById
}

// CleanupUserTokens 只清理可用用户的过期、空、重复 token，重复收敛为每组最新一个。
// 用户已删除/禁用/账号到期的 token 一律保留不删（页面过滤不显示）。
// 启动时、每小时任务与打开 token 列表前都会调用；多台客户端按 UUID 分组，不会互相踢下线。
func (us *UserService) CleanupUserTokens(now time.Time) {
	nowUnix := now.Unix()
	userById := loadUsersById()

	var tokens []model.UserToken
	DB.Order("created_at desc, id desc").Find(&tokens)
	seen := make(map[string]bool, len(tokens))
	var deleteIds []uint
	for i := range tokens {
		ut := &tokens[i]
		if !tokenUserUsable(userById[ut.UserId], now) {
			continue
		}
		if ut.Token == "" || ut.ExpiredAt <= nowUnix {
			deleteIds = append(deleteIds, ut.Id)
			continue
		}
		// 回填旧记录来源，后续列表与单会话规则才分得清网页/客户端。
		if ut.Source == "" {
			source := model.LoginLogClientApp
			if isLegacyWebToken(ut) {
				source = model.LoginLogClientWebAdmin
			}
			DB.Model(&model.UserToken{}).Where("id = ?", ut.Id).Update("source", source)
			ut.Source = source
		}
		if ut.LastUsedAt == 0 {
			lastUsed := time.Time(ut.UpdatedAt).Unix()
			if lastUsed <= 0 {
				lastUsed = time.Time(ut.CreatedAt).Unix()
			}
			if lastUsed > 0 {
				DB.Model(&model.UserToken{}).Where("id = ?", ut.Id).Update("last_used_at", lastUsed)
				ut.LastUsedAt = lastUsed
			}
		}
		key := tokenDedupeKey(ut)
		if seen[key] {
			deleteIds = append(deleteIds, ut.Id)
			continue
		}
		seen[key] = true
	}
	if len(deleteIds) > 0 {
		DB.Where("id IN ?", deleteIds).Delete(&model.UserToken{})
	}
}

// enrichTokenHostnames 用设备表补主机名。设备改名后下次上报 sysinfo，列表随之更新；
// 登录时存下的主机名作兜底，设备记录被删也不至于完全认不出。
func enrichTokenHostnames(tokens []model.UserToken) {
	for i := range tokens {
		ut := &tokens[i]
		if isWebToken(ut) {
			if ut.Source == "" {
				ut.Source = model.LoginLogClientWebAdmin
			}
			continue
		}
		if ut.Source == "" {
			ut.Source = model.LoginLogClientApp
		}
		peer := &model.Peer{}
		var peers []model.Peer
		if ut.DeviceUuid != "" {
			DB.Where("uuid = ?", ut.DeviceUuid).Order("row_id desc").Limit(1).Find(&peers)
		}
		if len(peers) == 0 && ut.DeviceId != "" {
			DB.Where("id = ?", ut.DeviceId).Order("row_id desc").Limit(1).Find(&peers)
		}
		if len(peers) > 0 {
			peer = &peers[0]
		}
		if peer.Hostname != "" {
			ut.Hostname = peer.Hostname
		}
		if ut.LastUsedAt == 0 {
			ut.LastUsedAt = time.Time(ut.UpdatedAt).Unix()
		}
	}
}
