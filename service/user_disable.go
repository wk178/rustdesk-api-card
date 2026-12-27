package service

import (
	"errors"

	"github.com/lejianwen/rustdesk-api/v2/model"
)

// ErrUserDisabled 手动禁用提示（与到期 ErrUserExpired 区分）。
var ErrUserDisabled = errors.New("检测到该账号存在违规行为，已被限制登录。如有疑问，请联系客服申诉。")

// SetUserDisabled 管理员手动禁用/启用用户。
// 禁用：status=DISABLED 并踢掉全部 token；名额/到期/绑定不动，续费不自动解除。
// 保护：不能禁用自己；不能禁用最后一个管理员。
func (us *UserService) SetUserDisabled(operator, target *model.User, disabled bool) error {
	if target == nil || target.Id == 0 {
		return errors.New("用户不存在")
	}
	if disabled {
		if operator != nil && operator.Id == target.Id {
			return errors.New("不能禁用自己")
		}
		if us.IsAdmin(target) && us.getAdminUserCount() <= 1 {
			return errors.New("最后一个管理员不能禁用")
		}
		if err := DB.Model(&model.User{}).Where("id = ?", target.Id).
			Updates(map[string]interface{}{"status": model.COMMON_STATUS_DISABLED, "manually_disabled": true}).Error; err != nil {
			return err
		}
		return us.FlushToken(target)
	}
	return DB.Model(&model.User{}).Where("id = ?", target.Id).
		Updates(map[string]interface{}{"status": model.COMMON_STATUS_ENABLE, "manually_disabled": false}).Error
}

// IsManuallyDisabled 是否被管理员手动禁用（区别于到期）。
func (us *UserService) IsManuallyDisabled(u *model.User) bool {
	return u != nil && u.ManuallyDisabled
}
