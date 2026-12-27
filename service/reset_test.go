package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/lejianwen/rustdesk-api/v2/config"
	"github.com/lejianwen/rustdesk-api/v2/lib/jwt"
	"github.com/lejianwen/rustdesk-api/v2/lib/lock"
	"github.com/lejianwen/rustdesk-api/v2/model"
	"github.com/lejianwen/rustdesk-api/v2/utils"
	log "github.com/sirupsen/logrus"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestResetSystem(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	err = db.AutoMigrate(
		&model.Version{}, &model.User{}, &model.UserToken{}, &model.Tag{},
		&model.AddressBook{}, &model.Peer{}, &model.Group{}, &model.UserThird{},
		&model.Oauth{}, &model.LoginLog{}, &model.ShareRecord{}, &model.AuditConn{},
		&model.AuditFile{}, &model.AddressBookCollection{}, &model.AddressBookCollectionRule{},
		&model.ServerCmd{}, &model.DeviceGroup{}, &model.Card{}, &model.DeviceBinding{},
		&model.CardLog{}, &model.Setting{}, &model.PayQr{},
	)
	if err != nil {
		t.Fatal(err)
	}
	New(&config.Config{}, db, log.New(), jwt.NewJwt("", 0), lock.NewLocal())
	s := AllService.CardService

	oldDir := resetBackupDir
	resetBackupDir = t.TempDir()
	defer func() { resetBackupDir = oldDir }()

	// 造数据：组、admin（改过密码）、普通用户、卡、设置、收款码
	db.Create(&model.Group{Name: "默认组", Type: model.GroupTypeDefault})
	db.Create(&model.Group{Name: "共享组", Type: model.GroupTypeShare})
	db.Create(&model.Group{Name: "租期1个月", Type: 1})
	hash, _ := utils.EncryptPassword("mysecret1")
	isAdmin := true
	admin := &model.User{Username: "admin", Nickname: "Admin", Password: hash,
		IsAdmin: &isAdmin, Status: model.COMMON_STATUS_ENABLE, GroupId: 3,
		ExpireAt: 123456, DeviceLimit: 5}
	db.Create(admin)
	notAdmin := false
	db.Create(&model.User{Username: "wecker", Password: hash, IsAdmin: &notAdmin,
		Status: model.COMMON_STATUS_ENABLE, GroupId: 3})
	db.Create(&model.Card{CodeHash: "h1", Type: model.CardTypeTime, Days: 30, Status: model.CardStatusUnused})
	db.Create(&model.Setting{Key: "download_url", Value: "https://example.com"})
	db.Create(&model.PayQr{Name: "我的码", Channel: model.PayQrChannelWechat, Enabled: true})
	db.Create(&model.Version{Version: 270})

	// 密码错不执行
	if _, err := s.ResetSystem(admin, "wrong"); err == nil {
		t.Fatal("密码错应报错")
	}
	var cnt int64
	db.Model(&model.User{}).Count(&cnt)
	if cnt != 2 {
		t.Fatalf("密码错后用户数=%d want 2", cnt)
	}
	// 非管理员不执行
	wecker := &model.User{}
	db.Where("username = ?", "wecker").First(wecker)
	if _, err := s.ResetSystem(wecker, "mysecret1"); err == nil {
		t.Fatal("非管理员应报错")
	}

	backup, err := s.ResetSystem(admin, "mysecret1")
	if err != nil {
		t.Fatal(err)
	}
	if backup == "" {
		t.Fatal("应返回备份文件名")
	}
	if _, err := os.Stat(filepath.Join(resetBackupDir, backup)); err != nil {
		t.Fatalf("备份文件不存在: %v", err)
	}

	// 只剩 admin，密码恢复初始密码 admin，状态恢复
	var users []model.User
	db.Find(&users)
	if len(users) != 1 || users[0].Username != "admin" {
		t.Fatalf("重置后用户=%+v", users)
	}
	ok, _, _ := utils.VerifyPassword(users[0].Password, "admin")
	if !ok {
		t.Fatal("admin 密码应恢复为初始密码 admin")
	}
	if users[0].ExpireAt != 0 || users[0].DeviceLimit != 0 ||
		users[0].Status != model.COMMON_STATUS_ENABLE || !*users[0].IsAdmin {
		t.Fatalf("admin 状态未恢复: %+v", users[0])
	}
	// 组恢复：默认组/共享组/归类组，admin 在默认组
	var groups []model.Group
	db.Order("id").Find(&groups)
	names := map[string]uint{}
	for _, g := range groups {
		names[g.Name] = g.Id
	}
	for _, n := range append([]string{"默认组", "共享组"}, CardGroupNames...) {
		if names[n] == 0 {
			t.Fatalf("缺组 %s，现 %v", n, names)
		}
	}
	if users[0].GroupId != names["默认组"] {
		t.Fatalf("admin 组=%d want 默认组 %d", users[0].GroupId, names["默认组"])
	}
	// 卡/设置清空，收款码种子恢复，Version 保留
	db.Model(&model.Card{}).Count(&cnt)
	if cnt != 0 {
		t.Fatalf("卡未清空 %d", cnt)
	}
	db.Model(&model.Setting{}).Count(&cnt)
	if cnt != 0 {
		t.Fatalf("设置未清空 %d", cnt)
	}
	db.Model(&model.PayQr{}).Count(&cnt)
	if cnt != 2 {
		t.Fatalf("收款码种子应恢复 2 张，现 %d", cnt)
	}
	db.Model(&model.Version{}).Count(&cnt)
	if cnt != 1 {
		t.Fatalf("Version 应保留，现 %d", cnt)
	}
}
