package service

// 卡密自动归类（v1.0.9）：注册与续费按卡面额进对应租期组，
// 扩容卡不改组，豁免账号（admin/wecker/VIP/长期组）续费不移组。

import (
	"github.com/lejianwen/rustdesk-api/v2/model"
	"gorm.io/gorm"
)

// CardGroupNames 归类用到的全部组名。
var CardGroupNames = []string{
	"7天试用", "租期1个月", "租期3个月", "租期6个月", "租期12个月", "长期用户", "其它租期",
}

// CardGroupName 卡面额对应的组名；扩容卡返回空（不改组）。
func CardGroupName(cardType string, days int) string {
	switch cardType {
	case model.CardTypePermanent:
		return "长期用户"
	case model.CardTypeTime:
		switch days {
		case 7:
			return "7天试用"
		case 30:
			return "租期1个月"
		case 90:
			return "租期3个月"
		case 180:
			return "租期6个月"
		case 365:
			return "租期12个月"
		default:
			return "其它租期"
		}
	}
	return ""
}

// ensureCardGroup 按名找组，没有就建（普通组 type=1）。事务内调用。
func ensureCardGroup(tx *gorm.DB, name string) (uint, error) {
	g := &model.Group{}
	tx.Where("name = ?", name).First(g)
	if g.Id > 0 {
		return g.Id, nil
	}
	g = &model.Group{Name: name, Type: 1}
	if err := tx.Create(g).Error; err != nil {
		return 0, err
	}
	return g.Id, nil
}

// cardGroupId 卡面额对应的组 id；扩容卡返回 0 表示不改组。
func cardGroupId(tx *gorm.DB, cardType string, days int) (uint, error) {
	name := CardGroupName(cardType, days)
	if name == "" {
		return 0, nil
	}
	return ensureCardGroup(tx, name)
}

// EnsureCardGroups 迁移时调用：旧「测试用户」组改名为「7天试用」
// （已有 7天试用 则不动），并补齐全部归类组。幂等。
func (s *CardService) EnsureCardGroups() error {
	return DB.Transaction(func(tx *gorm.DB) error {
		var trial int64
		tx.Model(&model.Group{}).Where("name = ?", "7天试用").Count(&trial)
		if trial == 0 {
			if err := tx.Model(&model.Group{}).Where("name = ?", "测试用户").
				Update("name", "7天试用").Error; err != nil {
				return err
			}
		}
		for _, name := range CardGroupNames {
			if _, err := ensureCardGroup(tx, name); err != nil {
				return err
			}
		}
		return nil
	})
}
