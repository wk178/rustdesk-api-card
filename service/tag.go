package service

import (
	"encoding/json"

	"github.com/lejianwen/rustdesk-api/v2/model"
	"gorm.io/gorm"
)

type TagService struct {
}

func (s *TagService) Info(id uint) *model.Tag {
	p := &model.Tag{}
	DB.Where("id = ?", id).First(p)
	return p
}
func (s *TagService) InfoByUserIdAndNameAndCollectionId(userid uint, name string, cid uint) *model.Tag {
	p := &model.Tag{}
	DB.Where("user_id = ? and name = ? and collection_id = ?", userid, name, cid).First(p)
	return p
}

func (s *TagService) ListByUserId(userId uint) (res *model.TagList) {
	res = s.List(1, 1000, func(tx *gorm.DB) {
		tx.Where("user_id = ?", userId)
	})
	return
}
func (s *TagService) ListByUserIdAndCollectionId(userId, cid uint) (res *model.TagList) {
	res = s.List(1, 1000, func(tx *gorm.DB) {
		tx.Where("user_id = ? and collection_id = ?", userId, cid)
		tx.Order("name asc")
	})
	return
}
func (s *TagService) UpdateTags(userId uint, tags map[string]uint) {
	tx := DB.Begin()
	//先查询所有tag
	var allTags []*model.Tag
	tx.Where("user_id = ?", userId).Find(&allTags)
	for _, t := range allTags {
		if _, ok := tags[t.Name]; !ok {
			//删除
			tx.Delete(t)
		} else {
			if tags[t.Name] != t.Color {
				//更新
				t.Color = tags[t.Name]
				tx.Save(t)
			}
			//移除
			delete(tags, t.Name)
		}
	}
	//新增
	for tag, color := range tags {
		t := &model.Tag{}
		t.Name = tag
		t.Color = color
		t.UserId = userId
		tx.Create(t)
	}
	tx.Commit()
}

// InfoById 根据用户id取用户信息
func (s *TagService) InfoById(id uint) *model.Tag {
	u := &model.Tag{}
	DB.Where("id = ?", id).First(u)
	return u
}

func (s *TagService) List(page, pageSize uint, where func(tx *gorm.DB)) (res *model.TagList) {
	res = &model.TagList{}
	res.Page = int64(page)
	res.PageSize = int64(pageSize)
	tx := DB.Model(&model.Tag{})
	if where != nil {
		where(tx)
	}
	tx.Count(&res.Total)
	tx.Scopes(Paginate(page, pageSize))
	tx.Find(&res.Tags)
	return
}

// Create 创建
func (s *TagService) Create(u *model.Tag) error {
	res := DB.Create(u).Error
	return res
}

// Delete 删标签（v1.0.8）：连带清该用户该地址簿下条目 JSON 里的同名标签，不碰别人。
func (s *TagService) Delete(u *model.Tag) error {
	tag := s.InfoById(u.Id)
	if tag.Id == 0 {
		return DB.Delete(u).Error
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var abs []model.AddressBook
		if err := tx.Where("user_id = ? AND collection_id = ?", tag.UserId, tag.CollectionId).
			Find(&abs).Error; err != nil {
			return err
		}
		for i := range abs {
			var names []string
			if err := json.Unmarshal([]byte(abs[i].Tags.String()), &names); err != nil {
				continue
			}
			kept := names[:0]
			changed := false
			for _, n := range names {
				if n == tag.Name {
					changed = true
					continue
				}
				kept = append(kept, n)
			}
			if !changed {
				continue
			}
			b, _ := json.Marshal(kept)
			if err := tx.Model(&model.AddressBook{}).Where("row_id = ?", abs[i].RowId).
				Update("tags", string(b)).Error; err != nil {
				return err
			}
		}
		return tx.Delete(&model.Tag{}, tag.Id).Error
	})
}

// Update 更新
func (s *TagService) Update(u *model.Tag) error {
	return DB.Model(u).Select("*").Omit("created_at").Updates(u).Error
}
