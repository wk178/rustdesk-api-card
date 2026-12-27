package service

// 重置系统（v1.1.0）：恢复原始状态，只留操作者 admin（密码恢复为初始密码）。
// 重置前自动备份 SQLite 数据库到 data/backup-before-reset-YYYYMMDD-HHMMSS.db，
// 备份失败中止、不删任何数据。服务器密钥对在 /data 卷里，不在此处处理。

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lejianwen/rustdesk-api/v2/model"
	"github.com/lejianwen/rustdesk-api/v2/utils"
	"gorm.io/gorm"
)

// resetBackupDir 备份目录（相对工作目录，与 sqlite 库 ./data/rustdeskapi.db 同目录）。
var resetBackupDir = "data"

// ResetSystem 校验 admin 身份与密码后重置，返回备份文件名。
func (s *CardService) ResetSystem(adminUser *model.User, password string) (string, error) {
	if adminUser == nil || adminUser.Id == 0 || adminUser.IsAdmin == nil || !*adminUser.IsAdmin {
		return "", errors.New("只有管理员可以重置系统")
	}
	// 以库里最新记录为准校验密码，防会话里的旧数据
	cur := &model.User{}
	DB.Where("id = ?", adminUser.Id).First(cur)
	if cur.Id == 0 || cur.IsAdmin == nil || !*cur.IsAdmin {
		return "", errors.New("只有管理员可以重置系统")
	}
	ok, _, err := utils.VerifyPassword(cur.Password, password)
	if err != nil || !ok {
		return "", errors.New("admin 密码不正确，未执行重置")
	}

	backupName, err := backupDatabaseBeforeReset()
	if err != nil {
		return "", err
	}

	err = DB.Transaction(func(tx *gorm.DB) error {
		// 全表清空（Version 表保留，不在此列）
		models := []interface{}{
			&model.UserToken{}, &model.LoginLog{}, &model.AuditConn{}, &model.AuditFile{},
			&model.ShareRecord{}, &model.AddressBook{}, &model.AddressBookCollection{},
			&model.AddressBookCollectionRule{}, &model.Tag{}, &model.UserThird{},
			&model.Oauth{}, &model.Peer{}, &model.DeviceGroup{}, &model.Card{},
			&model.CardLog{}, &model.DeviceBinding{}, &model.Setting{}, &model.PayQr{},
			&model.ServerCmd{}, &model.Group{},
		}
		for _, m := range models {
			if err := tx.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(m).Error; err != nil {
				return err
			}
		}
		// 用户只留 admin 本人
		if err := tx.Where("id <> ?", cur.Id).Delete(&model.User{}).Error; err != nil {
			return err
		}
		// 重建默认组/共享组/归类租期组（默认组先建，ID 填空缺应为 1）
		def := &model.Group{Name: "默认组", Type: model.GroupTypeDefault}
		if err := tx.Create(def).Error; err != nil {
			return err
		}
		if err := tx.Create(&model.Group{Name: "共享组", Type: model.GroupTypeShare}).Error; err != nil {
			return err
		}
		for _, name := range CardGroupNames {
			if _, err := ensureCardGroup(tx, name); err != nil {
				return err
			}
		}
		// admin 恢复原始状态：密码恢复为初始密码（ADMIN_PASSWORD 环境变量，
		// 未设则 "admin"），组回默认组、永久、不限台数、启用
		initPwd := os.Getenv("ADMIN_PASSWORD")
		if initPwd == "" {
			initPwd = "admin"
		}
		hash, err := utils.EncryptPassword(initPwd)
		if err != nil {
			return err
		}
		isAdmin := true
		return tx.Model(&model.User{}).Where("id = ?", cur.Id).Updates(map[string]interface{}{
			"password":          hash,
			"group_id":          def.Id,
			"expire_at":         0,
			"device_limit":      0,
			"status":            model.COMMON_STATUS_ENABLE,
			"manually_disabled": false,
			"is_admin":          &isAdmin,
		}).Error
	})
	if err != nil {
		return "", fmt.Errorf("重置失败（备份已保存为 %s）：%w", backupName, err)
	}
	// 收款码恢复种子图（表已清空，SeedPayQrs 会重新导入）
	if err := s.SeedPayQrs(); err != nil {
		return backupName, fmt.Errorf("重置完成但收款码种子恢复失败：%w", err)
	}
	if Logger != nil {
		Logger.Warnf("system reset by admin %s, backup %s", cur.Username, backupName)
	}
	return backupName, nil
}

// backupDatabaseBeforeReset 用 VACUUM INTO 做一致性备份；非 sqlite 或失败直接报错。
func backupDatabaseBeforeReset() (string, error) {
	if DB.Dialector.Name() != "sqlite" {
		return "", errors.New("当前数据库不是 SQLite，无法自动备份，已中止重置")
	}
	if err := os.MkdirAll(resetBackupDir, 0o755); err != nil {
		return "", fmt.Errorf("备份目录创建失败，已中止重置：%w", err)
	}
	name := "backup-before-reset-" + time.Now().Format("20060102-150405") + ".db"
	path := filepath.Join(resetBackupDir, name)
	for i := 1; ; i++ {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			break
		}
		name = fmt.Sprintf("backup-before-reset-%s-%d.db", time.Now().Format("20060102-150405"), i)
		path = filepath.Join(resetBackupDir, name)
	}
	// VACUUM INTO 不支持参数绑定，路径为程序生成，单引号转义后拼接
	escaped := strings.ReplaceAll(path, "'", "''")
	if err := DB.Exec("VACUUM INTO '" + escaped + "'").Error; err != nil {
		return "", fmt.Errorf("数据库备份失败，已中止重置：%w", err)
	}
	return name, nil
}
