package service

// 解绑清记录（v1.1.1）：管理员解绑时删绑定记录、该用户地址簿条目；
// 该 uuid 无其它绑定时再删 API peers、hbbs peer 记录并踢客户端 token，
// 避免 hbbs 旧记录残留导致重装后 ip/pk mismatch 不停换 ID。

import (
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/lejianwen/rustdesk-api/v2/model"
	_ "github.com/mattn/go-sqlite3"
	"gorm.io/gorm"
)

// HbbsDBPath hbbs 数据库路径，可用环境变量 HBBS_DB_PATH 覆盖（测试/特殊部署）。
func HbbsDBPath() string {
	if p := os.Getenv("HBBS_DB_PATH"); p != "" {
		return p
	}
	return "/data/db_v2.sqlite3"
}

// rawUuid API 里 uuid 为 base64 形式，hbbs 里为原始字符串，解码失败则原样用。
func rawUuid(uuid string) string {
	if b, err := base64.StdEncoding.DecodeString(uuid); err == nil && len(b) > 0 {
		return string(b)
	}
	return uuid
}

// deleteHbbsPeers 删 hbbs peer 表该 uuid 全部记录。库缺失/失败只记日志不中断解绑。
func deleteHbbsPeers(uuid string) {
	path := HbbsDBPath()
	if _, err := os.Stat(path); err != nil {
		log.Printf("unbind: hbbs db not found at %s, skip: %v", path, err)
		return
	}
	db, err := sql.Open("sqlite3", path+"?_busy_timeout=3000")
	if err != nil {
		log.Printf("unbind: open hbbs db failed: %v", err)
		return
	}
	defer db.Close()
	raw := rawUuid(uuid)
	res, err := db.Exec("DELETE FROM peer WHERE cast(uuid as text) = ? OR cast(uuid as text) = ?", raw, uuid)
	if err != nil {
		log.Printf("unbind: delete hbbs peer failed: %v", err)
		return
	}
	n, _ := res.RowsAffected()
	log.Printf("unbind: deleted %d hbbs peer rows", n)
}

// Unbind 管理员解绑设备：删绑定记录与该用户地址簿条目；
// 无其它绑定时清 peers/hbbs/token。名额立即释放。
func (s *CardService) Unbind(bindingId uint) error {
	b := &model.DeviceBinding{}
	DB.Where("id = ?", bindingId).First(b)
	if b.Id == 0 {
		return errors.New("绑定记录不存在")
	}
	var others int64
	DB.Model(&model.DeviceBinding{}).
		Where("device_uuid = ? and id <> ? and status in ?", b.DeviceUuid, b.Id,
			[]string{model.BindingStatusActive, model.BindingStatusBlocked}).
		Count(&others)
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&model.DeviceBinding{}, b.Id).Error; err != nil {
			return err
		}
		// 删该用户地址簿中指向该设备的条目（所有集合），不删其它用户
		if b.DeviceId != "" {
			if err := tx.Where("user_id = ? and id = ?", b.UserId, b.DeviceId).
				Delete(&model.AddressBook{}).Error; err != nil {
				return err
			}
		}
		if others == 0 {
			if err := tx.Where("uuid = ?", b.DeviceUuid).Delete(&model.Peer{}).Error; err != nil {
				return err
			}
			if err := tx.Where("device_uuid = ?", b.DeviceUuid).Delete(&model.UserToken{}).Error; err != nil {
				return err
			}
		}
		return tx.Create(&model.CardLog{
			Action: "unbind", UserId: b.UserId,
			Detail: fmt.Sprintf("binding=%d device=%s user=%d", b.Id, b.DeviceId, b.UserId),
		}).Error
	})
	if err != nil {
		return err
	}
	if others == 0 && strings.TrimSpace(b.DeviceUuid) != "" {
		// hbbs 清理在事务外，失败不回滚解绑
		done := make(chan struct{})
		go func() { deleteHbbsPeers(b.DeviceUuid); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			log.Printf("unbind: hbbs cleanup timeout")
		}
	}
	return nil
}
