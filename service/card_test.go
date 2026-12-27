package service

// 卡密版全流程测试：空库（内存 SQLite）验证定版规则。

import (
	"fmt"
	"testing"
	"time"

	"github.com/lejianwen/rustdesk-api/v2/config"
	"github.com/lejianwen/rustdesk-api/v2/lib/jwt"
	"github.com/lejianwen/rustdesk-api/v2/lib/lock"
	"github.com/lejianwen/rustdesk-api/v2/model"
	log "github.com/sirupsen/logrus"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupCardTest(t *testing.T) *CardService {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	err = db.AutoMigrate(&model.User{}, &model.Group{}, &model.UserToken{},
		&model.Card{}, &model.DeviceBinding{}, &model.CardLog{},
		&model.Peer{}, &model.AuditConn{}, &model.LoginLog{})
	if err != nil {
		t.Fatal(err)
	}
	New(&config.Config{}, db, log.New(), jwt.NewJwt("", 0), lock.NewLocal())
	// 基础组：默认组1、VIP用户、长期用户
	db.Create(&model.Group{Name: "默认组", Type: model.GroupTypeDefault})
	db.Create(&model.Group{Name: "VIP用户", Type: 1})
	db.Create(&model.Group{Name: "长期用户", Type: 1})
	isAdmin := true
	db.Create(&model.User{Username: "admin", Nickname: "Admin", IsAdmin: &isAdmin,
		Status: model.COMMON_STATUS_ENABLE, GroupId: 1, DeviceLimit: 0})
	return AllService.CardService
}

func mustGen(t *testing.T, s *CardService, typ string, days, delta, count int) []string {
	t.Helper()
	res, err := s.Generate(typ, days, delta, count, "test", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Codes) != count {
		t.Fatalf("codes %d != %d", len(res.Codes), count)
	}
	return res.Codes
}

func TestCardFullFlow(t *testing.T) {
	s := setupCardTest(t)
	timeCards := mustGen(t, s, model.CardTypeTime, 30, 0, 3)
	devCards := mustGen(t, s, model.CardTypeDevice, 0, 10, 2)

	// 扩容卡不能注册
	if _, err := s.RegisterByCard(devCards[0], "user01", "pass1234"); err != ErrCardDeviceReg {
		t.Fatalf("device card register err=%v", err)
	}
	// 注册默认 5 台
	r, err := s.RegisterByCard(timeCards[0], "user01", "pass1234")
	if err != nil {
		t.Fatal(err)
	}
	if r.DeviceLimit != 5 {
		t.Fatalf("limit=%d want 5", r.DeviceLimit)
	}
	// 同卡重复注册被拒
	if _, err := s.RegisterByCard(timeCards[0], "user02", "pass1234"); err != ErrCardInvalid {
		t.Fatalf("reuse register err=%v", err)
	}
	// 查询注册结果
	if _, err := s.QueryRegisterResult(timeCards[0], "user01", "pass1234"); err != nil {
		t.Fatalf("query result err=%v", err)
	}
	u := AllService.UserService.InfoByUsername("user01")

	// 绑满 5 台，第 6 台拒绝
	for i := 1; i <= 5; i++ {
		if err := s.CheckAndBindDevice(u, fmt.Sprintf("uuid-%d", i), fmt.Sprintf("id-%d", i)); err != nil {
			t.Fatalf("bind %d err=%v", i, err)
		}
	}
	if err := s.CheckAndBindDevice(u, "uuid-6", "id-6"); err != ErrDeviceLimit {
		t.Fatalf("6th device err=%v", err)
	}
	// 已绑定设备重复登录不占新名额
	if err := s.CheckAndBindDevice(u, "uuid-1", "id-1"); err != nil {
		t.Fatalf("rebind err=%v", err)
	}

	// 扩容累加 +10 -> 15，第 6 台可绑
	r, err = s.RedeemByCard(devCards[0], u)
	if err != nil {
		t.Fatal(err)
	}
	if r.DeviceLimit != 15 {
		t.Fatalf("limit after expand=%d want 15", r.DeviceLimit)
	}
	u = AllService.UserService.InfoById(u.Id)
	if err := s.CheckAndBindDevice(u, "uuid-6", "id-6"); err != nil {
		t.Fatalf("bind after expand err=%v", err)
	}
	// 同卡重复兑换被拒
	if _, err := s.RedeemByCard(devCards[0], u); err != ErrCardInvalid {
		t.Fatalf("reuse redeem err=%v", err)
	}

	// 时间卡续费叠加
	before := u.ExpireAt
	r, err = s.RedeemByCard(timeCards[1], u)
	if err != nil {
		t.Fatal(err)
	}
	if r.ExpireAt != before+30*86400 {
		t.Fatalf("renew expire=%d want %d", r.ExpireAt, before+30*86400)
	}

	// 到期禁用但不删令牌：把到期改到过去，造一个令牌，跑定时任务
	DB.Create(&model.UserToken{UserId: u.Id, Token: "tok-test", ExpiredAt: time.Now().Add(time.Hour).Unix()})
	DB.Model(&model.User{}).Where("id = ?", u.Id).
		Update("expire_at", time.Now().Add(-time.Hour).Unix())
	s.RunHourlyJobs(time.Now())
	u = AllService.UserService.InfoById(u.Id)
	if u.Status != model.COMMON_STATUS_DISABLED {
		t.Fatalf("status=%d want disabled", u.Status)
	}
	var tokCount int64
	DB.Model(&model.UserToken{}).Where("user_id = ?", u.Id).Count(&tokCount)
	if tokCount != 1 {
		t.Fatalf("tokens=%d want 1 retained", tokCount)
	}
	if res := AllService.UserService.TokenList(1, 100, func(tx *gorm.DB) { tx.Where("user_id = ?", u.Id) }); res.Total != 0 {
		t.Fatalf("expired user tokens in list=%d want 0", res.Total)
	}
	if AllService.UserService.CheckUserEnable(u) {
		t.Fatal("expired user still enabled")
	}

	// 过期 7 天内续费保留扩容（15 台保留），账号恢复
	r, err = s.RedeemByCard(timeCards[2], u)
	if err != nil {
		t.Fatal(err)
	}
	if r.Cleared || r.DeviceLimit != 15 {
		t.Fatalf("within grace cleared=%v limit=%d want false/15", r.Cleared, r.DeviceLimit)
	}
	u = AllService.UserService.InfoById(u.Id)
	if u.Status != model.COMMON_STATUS_ENABLE {
		t.Fatal("renewed user not re-enabled")
	}

	// 过期超 7 天续费清零回 5，超限绑定 blocked
	DB.Model(&model.User{}).Where("id = ?", u.Id).
		Update("expire_at", time.Now().Add(-8*24*time.Hour).Unix())
	s.RunHourlyJobs(time.Now())
	u = AllService.UserService.InfoById(u.Id)
	if u.DeviceLimit != 5 {
		t.Fatalf("cron clear limit=%d want 5", u.DeviceLimit)
	}
	var blocked int64
	DB.Model(&model.DeviceBinding{}).
		Where("user_id = ? and status = ?", u.Id, model.BindingStatusBlocked).Count(&blocked)
	if blocked != 1 { // 绑了 6 台，清零后超 1 台
		t.Fatalf("blocked=%d want 1", blocked)
	}
	// 再兑时间卡（已清零，不重复清零提示也可），再扩容恢复 blocked
	tc := mustGen(t, s, model.CardTypeTime, 30, 0, 1)
	if _, err := s.RedeemByCard(tc[0], u); err != nil {
		t.Fatal(err)
	}
	u = AllService.UserService.InfoById(u.Id)
	r, err = s.RedeemByCard(devCards[1], u)
	if err != nil {
		t.Fatal(err)
	}
	if r.DeviceLimit != 15 {
		t.Fatalf("re-expand limit=%d want 15", r.DeviceLimit)
	}
	DB.Model(&model.DeviceBinding{}).
		Where("user_id = ? and status = ?", u.Id, model.BindingStatusBlocked).Count(&blocked)
	if blocked != 0 {
		t.Fatalf("blocked after re-expand=%d want 0", blocked)
	}
}

func TestCardExpiryAndExempt(t *testing.T) {
	s := setupCardTest(t)
	// 卡密过期作废（180天窗口）
	codes := mustGen(t, s, model.CardTypeTime, 30, 0, 1)
	DB.Model(&model.Card{}).Where("code_hash = ?", HashCardCode(codes[0])).
		Update("expires_at", time.Now().Add(-time.Hour).Unix())
	if _, err := s.RegisterByCard(codes[0], "late01", "pass1234"); err != ErrCardExpired {
		t.Fatalf("expired card err=%v", err)
	}
	s.RunHourlyJobs(time.Now())
	c := s.FindCard(codes[0])
	if c.Status != model.CardStatusVoid {
		t.Fatalf("card status=%s want void", c.Status)
	}

	// 豁免：VIP 组用户到期不禁用、设备不限
	isAdmin := false
	vip := &model.User{Username: "vip01", Nickname: "vip01", IsAdmin: &isAdmin,
		Status: model.COMMON_STATUS_ENABLE, GroupId: 2, DeviceLimit: 5,
		ExpireAt: time.Now().Add(-24 * time.Hour).Unix()}
	DB.Create(vip)
	s.RunHourlyJobs(time.Now())
	vip = AllService.UserService.InfoById(vip.Id)
	if vip.Status != model.COMMON_STATUS_ENABLE {
		t.Fatal("vip disabled by cron")
	}
	if s.IsExpired(vip, time.Now()) {
		t.Fatal("vip considered expired")
	}
	for i := 0; i < 8; i++ {
		if err := s.CheckAndBindDevice(vip, fmt.Sprintf("vip-uuid-%d", i), "x"); err != nil {
			t.Fatalf("vip bind %d err=%v", i, err)
		}
	}
	// wecker 豁免
	w := &model.User{Username: "wecker", Nickname: "wecker", IsAdmin: &isAdmin,
		Status: model.COMMON_STATUS_ENABLE, GroupId: 1, DeviceLimit: 5,
		ExpireAt: time.Now().Add(-24 * time.Hour).Unix()}
	DB.Create(w)
	if !s.IsExempt(w) {
		t.Fatal("wecker not exempt")
	}
	// 仪表盘/统计/预警不报错
	d := s.Dashboard()
	if d["users_total"].(int64) < 3 {
		t.Fatalf("dashboard users=%v", d["users_total"])
	}
	if len(s.ExpiryWarnings("expired")) != 0 {
		t.Fatal("exempt users in expiry warnings")
	}
}
