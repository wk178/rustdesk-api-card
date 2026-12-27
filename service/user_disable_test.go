package service

import (
	"testing"
	"time"

	"github.com/lejianwen/rustdesk-api/v2/model"
)

func TestUserDisable(t *testing.T) {
	setupCardTest(t)
	us := AllService.UserService
	admin := us.InfoByUsername("admin")
	notAdmin := false
	u := &model.User{Username: "cust1", IsAdmin: &notAdmin, Status: model.COMMON_STATUS_ENABLE,
		GroupId: 1, DeviceLimit: 5, ExpireAt: time.Now().Add(30 * 24 * time.Hour).Unix()}
	if err := DB.Create(u).Error; err != nil {
		t.Fatal(err)
	}
	DB.Create(&model.UserToken{UserId: u.Id, Token: "tok1"})

	// 不能禁用自己 / 最后一个管理员
	if err := us.SetUserDisabled(admin, admin, true); err == nil {
		t.Fatal("disable self should fail")
	}
	// 禁用：状态+标记+踢 token
	if err := us.SetUserDisabled(admin, u, true); err != nil {
		t.Fatal(err)
	}
	got := us.InfoById(u.Id)
	if got.Status != model.COMMON_STATUS_DISABLED || !got.ManuallyDisabled {
		t.Fatalf("status=%d manual=%v", got.Status, got.ManuallyDisabled)
	}
	var n int64
	DB.Model(&model.UserToken{}).Where("user_id = ?", u.Id).Count(&n)
	if n != 0 {
		t.Fatalf("tokens not flushed: %d", n)
	}
	if us.CheckUserEnable(got) {
		t.Fatal("disabled user should not be enabled")
	}
	if ErrUserDisabled.Error() != "检测到该账号存在违规行为，已被限制登录。如有疑问，请联系客服申诉。" {
		t.Fatal("disabled message mismatch")
	}
	// 续费不解除手动禁用
	AllService.CardService.BatchRenew([]uint{u.Id}, 30)
	got = us.InfoById(u.Id)
	if !got.ManuallyDisabled || got.Status != model.COMMON_STATUS_DISABLED {
		t.Fatal("renewal must not clear manual disable")
	}
	// 启用恢复，名额/到期不变
	exp := got.ExpireAt
	if err := us.SetUserDisabled(admin, got, false); err != nil {
		t.Fatal(err)
	}
	got = us.InfoById(u.Id)
	if got.ManuallyDisabled || got.Status != model.COMMON_STATUS_ENABLE || got.ExpireAt != exp || got.DeviceLimit != 5 {
		t.Fatalf("enable restore wrong: %+v", got)
	}
	// 到期用户：status 禁用但无手动标记，不显示违规文案路径
	expU := &model.User{Username: "cust2", IsAdmin: &notAdmin, Status: model.COMMON_STATUS_DISABLED,
		GroupId: 1, DeviceLimit: 5, ExpireAt: time.Now().Add(-time.Hour).Unix()}
	DB.Create(expU)
	if us.IsManuallyDisabled(expU) {
		t.Fatal("expired user must not be manually disabled")
	}
	if !AllService.CardService.IsExpired(expU, time.Now()) {
		t.Fatal("expired check")
	}
	// 续费到期用户恢复启用
	AllService.CardService.BatchRenew([]uint{expU.Id}, 30)
	if us.InfoById(expU.Id).Status != model.COMMON_STATUS_ENABLE {
		t.Fatal("renewal should re-enable expired user")
	}
}
