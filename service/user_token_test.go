package service

import (
	"fmt"
	"testing"
	"time"

	"github.com/lejianwen/rustdesk-api/v2/model"
)

func TestUserTokenSessionsAndCleanup(t *testing.T) {
	setupCardTest(t)
	Config.App.TokenExpire = 7 * 24 * time.Hour
	us := AllService.UserService
	admin := us.InfoByUsername("admin")
	if admin.Id == 0 {
		t.Fatal("admin not found")
	}

	// 5 台被控端自动登录同一账号：每台一个 token，互不踢下线。
	for i := 1; i <= 5; i++ {
		ut, err := us.Login(admin, &model.LoginLog{
			UserId:   admin.Id,
			Client:   model.LoginLogClientApp,
			DeviceId: fmt.Sprintf("10000000%d", i),
			Hostname: fmt.Sprintf("PC-%d", i),
			Uuid:     fmt.Sprintf("uuid-%d", i),
			Ip:       "192.0.2.1",
			Platform: "Windows",
			Type:     model.LoginLogTypeAccount,
		})
		if err != nil || ut == nil || ut.Id == 0 || ut.Source != model.LoginLogClientApp || ut.Hostname == "" {
			t.Fatalf("client login %d bad token %+v", i, ut)
		}
		var llog model.LoginLog
		DB.Order("id desc").First(&llog)
		if llog.UserTokenId != ut.Id {
			t.Fatalf("login log user_token_id=%d want token id %d", llog.UserTokenId, ut.Id)
		}
	}

	// 网页后台登录两次只留最新一个，且不影响 5 台客户端。
	for i := 0; i < 2; i++ {
		ut, err := us.Login(admin, &model.LoginLog{
			UserId:   admin.Id,
			Client:   model.LoginLogClientWebAdmin,
			Ip:       "192.0.2.2",
			Platform: "Windows",
			Type:     model.LoginLogTypeAccount,
		})
		if err != nil || ut == nil || ut.Id == 0 || ut.Source != model.LoginLogClientWebAdmin {
			t.Fatalf("web login bad token %+v", ut)
		}
	}
	// 某一台客户端重新登录只替换它自己。
	_, _ = us.Login(admin, &model.LoginLog{
		UserId:   admin.Id,
		Client:   model.LoginLogClientApp,
		DeviceId: "100000001",
		Hostname: "PC-1",
		Uuid:     "uuid-1",
		Ip:       "192.0.2.1",
		Platform: "Windows",
		Type:     model.LoginLogTypeAccount,
	})

	var total, webCount, clientCount int64
	DB.Model(&model.UserToken{}).Where("user_id = ?", admin.Id).Count(&total)
	DB.Model(&model.UserToken{}).Where("user_id = ? AND source = ?", admin.Id, model.LoginLogClientWebAdmin).Count(&webCount)
	DB.Model(&model.UserToken{}).Where("user_id = ? AND source = ?", admin.Id, model.LoginLogClientApp).Count(&clientCount)
	if total != 6 || webCount != 1 || clientCount != 5 {
		t.Fatalf("tokens total=%d web=%d client=%d, want 6/1/5", total, webCount, clientCount)
	}

	// 塞入各类无效 token：过期、空 token、用户不存在、用户禁用、账号到期。
	now := time.Now()
	future := now.Add(time.Hour).Unix()
	DB.Create(&model.UserToken{UserId: admin.Id, Source: "app", DeviceUuid: "uuid-expired", Token: "expired", ExpiredAt: now.Add(-time.Hour).Unix()})
	DB.Create(&model.UserToken{UserId: admin.Id, Source: "app", DeviceUuid: "uuid-empty", Token: "", ExpiredAt: future})
	DB.Create(&model.UserToken{UserId: 9999, Source: "app", DeviceUuid: "uuid-orphan", Token: "orphan", ExpiredAt: future})
	disabled := &model.User{Username: "disabled01", Status: model.COMMON_STATUS_DISABLED, GroupId: 1, DeviceLimit: 5}
	DB.Create(disabled)
	DB.Create(&model.UserToken{UserId: disabled.Id, Source: "app", DeviceUuid: "uuid-disabled", Token: "disabled", ExpiredAt: future})
	expiredUser := &model.User{Username: "expired01", Status: model.COMMON_STATUS_ENABLE, GroupId: 1, DeviceLimit: 5, ExpireAt: now.Add(-time.Hour).Unix()}
	DB.Create(expiredUser)
	DB.Create(&model.UserToken{UserId: expiredUser.Id, Source: "app", DeviceUuid: "uuid-expired-user", Token: "expired-user", ExpiredAt: future})
	// 主机名以设备表为准（改名后列表更新）。
	DB.Create(&model.Peer{Id: "100000002", Uuid: "uuid-2", Hostname: "PC-2-RENAMED", UserId: admin.Id})

	// 打开列表前自动清理：只剩 6 个有效 token，无残留。
	res := us.TokenList(1, 100, nil)
	if res.Total != 6 || len(res.UserTokens) != 6 {
		t.Fatalf("token list total=%d len=%d, want 6/6", res.Total, len(res.UserTokens))
	}
	foundRenamed := false
	for _, ut := range res.UserTokens {
		if ut.Token == "" || ut.ExpiredAt <= now.Unix() {
			t.Fatalf("invalid token remained: %+v", ut)
		}
		if ut.DeviceId == "100000002" && ut.Hostname == "PC-2-RENAMED" {
			foundRenamed = true
		}
		if ut.Source == model.LoginLogClientApp && (ut.DeviceId == "" || ut.Hostname == "") {
			t.Fatalf("client token missing device/hostname: %+v", ut)
		}
	}
	if !foundRenamed {
		t.Fatal("hostname not enriched from peer")
	}
	// 已删除/禁用/到期用户的 token 保留在库里不删，只是不在列表显示。
	var remain, protected int64
	DB.Model(&model.UserToken{}).Count(&remain)
	if remain != 9 {
		t.Fatalf("db tokens remain=%d, want 9 (6 valid + 3 protected)", remain)
	}
	DB.Model(&model.UserToken{}).Where("token IN ?", []string{"orphan", "disabled", "expired-user"}).Count(&protected)
	if protected != 3 {
		t.Fatalf("protected tokens=%d, want 3 retained", protected)
	}
}
