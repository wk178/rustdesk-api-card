package service

import (
	"errors"

	"github.com/lejianwen/rustdesk-api/v2/model"
	"gorm.io/gorm"
)

type GroupService struct {
}

// InfoById 根据用户id取用户信息
func (us *GroupService) InfoById(id uint) *model.Group {
	u := &model.Group{}
	DB.Where("id = ?", id).First(u)
	return u
}

func (us *GroupService) List(page, pageSize uint, where func(tx *gorm.DB)) (res *model.GroupList) {
	res = &model.GroupList{}
	res.Page = int64(page)
	res.PageSize = int64(pageSize)
	tx := DB.Model(&model.Group{})
	if where != nil {
		where(tx)
	}
	tx.Count(&res.Total)
	tx.Scopes(Paginate(page, pageSize))
	tx.Find(&res.Groups)
	return
}

// Create 创建
func (us *GroupService) Create(u *model.Group) error {
	res := DB.Create(u).Error
	return res
}

// Delete 删群组（v1.0.8）：系统组（默认/共享）不许删；
// 组内用户先移到默认组，指向该组的地址簿规则一并删，防 ID 复用误授权。
func (us *GroupService) Delete(u *model.Group) error {
	g := us.InfoById(u.Id)
	if g.Id == 0 {
		return errors.New("ItemNotFound")
	}
	// type=1 是普通组（默认组也是 1），系统组按 id=1 默认组与共享组识别
	if g.Id == 1 || (g.Type == model.GroupTypeShare && (g.Name == "共享组" || g.Name == "Share Group")) {
		return errors.New("SystemGroupCannotDelete")
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		def := &model.Group{}
		tx.Where("id = ?", 1).First(def)
		defId := def.Id
		if defId == 0 {
			defId = 1
		}
		if err := tx.Model(&model.User{}).Where("group_id = ?", g.Id).
			Update("group_id", defId).Error; err != nil {
			return err
		}
		if err := tx.Where("type = ? AND to_id = ?", model.ShareAddressBookRuleTypeGroup, g.Id).
			Delete(&model.AddressBookCollectionRule{}).Error; err != nil {
			return err
		}
		return tx.Delete(&model.Group{}, g.Id).Error
	})
}

// Update 更新
func (us *GroupService) Update(u *model.Group) error {
	return DB.Model(u).Updates(u).Error
}

// DeviceGroupInfoById 根据用户id取用户信息
func (us *GroupService) DeviceGroupInfoById(id uint) *model.DeviceGroup {
	u := &model.DeviceGroup{}
	DB.Where("id = ?", id).First(u)
	return u
}

func (us *GroupService) DeviceGroupList(page, pageSize uint, where func(tx *gorm.DB)) (res *model.DeviceGroupList) {
	res = &model.DeviceGroupList{}
	res.Page = int64(page)
	res.PageSize = int64(pageSize)
	tx := DB.Model(&model.DeviceGroup{})
	if where != nil {
		where(tx)
	}
	tx.Count(&res.Total)
	tx.Scopes(Paginate(page, pageSize))
	tx.Find(&res.DeviceGroups)
	return
}

func (us *GroupService) DeviceGroupCreate(u *model.DeviceGroup) error {
	res := DB.Create(u).Error
	return res
}

// DeviceGroupDelete 删设备组（v1.0.8）：先清 peer 的 group_id 防 ID 复用串组。
func (us *GroupService) DeviceGroupDelete(u *model.DeviceGroup) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.Peer{}).Where("group_id = ?", u.Id).
			Update("group_id", 0).Error; err != nil {
			return err
		}
		return tx.Delete(&model.DeviceGroup{}, u.Id).Error
	})
}

func (us *GroupService) DeviceGroupUpdate(u *model.DeviceGroup) error {
	return DB.Model(u).Updates(u).Error
}
