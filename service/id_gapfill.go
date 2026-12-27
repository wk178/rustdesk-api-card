package service

// ID 填空缺（v1.0.8）：页面看得到 ID 的表，新建记录分配最小空缺 ID，
// 无空缺才 max+1，ID 不再随删除无限变大。现有 ID 不重排。
// 用 GORM Create 回调统一覆盖所有插入路径（后台新建、卡密注册、
// 客户端登录建 token/日志、批量创建、普通用户侧同表新建等），
// 全局锁串行化「分配+插入」防并发撞主键（单进程部署）。
// 不纳入：设备 ID、卡密/卡密日志/设备绑定/系统设置等内部 ID。

import (
	"reflect"
	"sync"

	"github.com/lejianwen/rustdesk-api/v2/model"
	"gorm.io/gorm"
)

var gapFillMu sync.Mutex

var gapFillTypes = map[reflect.Type]bool{
	reflect.TypeOf(model.User{}):                  true,
	reflect.TypeOf(model.Group{}):                 true,
	reflect.TypeOf(model.DeviceGroup{}):           true,
	reflect.TypeOf(model.Tag{}):                   true,
	reflect.TypeOf(model.AddressBookCollection{}): true,
	reflect.TypeOf(model.ShareRecord{}):           true,
	reflect.TypeOf(model.LoginLog{}):              true,
	reflect.TypeOf(model.AuditConn{}):             true,
	reflect.TypeOf(model.AuditFile{}):             true,
	reflect.TypeOf(model.UserToken{}):             true,
	reflect.TypeOf(model.Oauth{}):                 true,
	reflect.TypeOf(model.PayQr{}):                 true,
}

func registerGapFillCallbacks(db *gorm.DB) {
	if db == nil {
		return
	}
	// 同一 DB 重复注册会报错，忽略即可（测试里每个新 DB 各注册一次）。
	_ = db.Callback().Create().Before("gorm:create").Register("gapfill:assign", gapFillAssign)
	_ = db.Callback().Create().After("gorm:create").Register("gapfill:unlock", func(tx *gorm.DB) {
		if tx.Statement != nil && tx.Statement.Context != nil {
			// 仅当本次创建确实上过锁才解锁，标记存在 Statement.Settings。
			if _, ok := tx.Statement.Settings.Load("gapfill:locked"); ok {
				tx.Statement.Settings.Delete("gapfill:locked")
				gapFillMu.Unlock()
			}
		}
	})
}

// gapFillAssign 在插入前给 Id==0 的记录分配最小空缺 ID 并上锁，
// 锁在插入完成后的回调里释放，分配与插入对其他创建串行。
func gapFillAssign(tx *gorm.DB) {
	if tx.Statement == nil || tx.Statement.Schema == nil {
		return
	}
	if !gapFillTypes[tx.Statement.Schema.ModelType] {
		return
	}
	targets := gapFillTargets(tx.Statement.Dest)
	need := 0
	for _, t := range targets {
		if *t.Id == 0 {
			need++
		}
	}
	if need == 0 {
		return
	}
	gapFillMu.Lock()
	tx.Statement.Settings.Store("gapfill:locked", true)

	table := tx.Statement.Schema.Table
	// 用同一连接（事务内可见未提交数据）查现有 ID。
	q := tx.Session(&gorm.Session{NewDB: true})
	var ids []uint
	if err := q.Table(table).Pluck("id", &ids).Error; err != nil {
		// 表还不存在（迁移期）等情况：不分配，走数据库自增。
		return
	}
	used := make(map[uint]bool, len(ids)+need)
	for _, id := range ids {
		used[id] = true
	}
	for _, t := range targets {
		if *t.Id != 0 {
			used[*t.Id] = true
		}
	}
	next := uint(1)
	for _, t := range targets {
		if *t.Id != 0 {
			continue
		}
		for used[next] {
			next++
		}
		*t.Id = next
		used[next] = true
		next++
	}
}

type gapFillTarget struct {
	Id *uint
}

// gapFillTargets 从 Dest（*Model / []*Model / []Model / *[]Model）
// 取出每个元素的 Id 字段指针。Id 在内嵌 IdModel 中。
func gapFillTargets(dest interface{}) []*gapFillTarget {
	if dest == nil {
		return nil
	}
	v := reflect.ValueOf(dest)
	for v.Kind() == reflect.Ptr {
		if v.IsNil() {
			return nil
		}
		// *[]Model 需要解引用到 slice；*Model 保持指针取字段。
		if v.Elem().Kind() == reflect.Slice {
			v = v.Elem()
			break
		}
		break
	}
	var elems []reflect.Value
	if v.Kind() == reflect.Slice {
		for i := 0; i < v.Len(); i++ {
			elems = append(elems, v.Index(i))
		}
	} else {
		elems = append(elems, v)
	}
	var out []*gapFillTarget
	for _, e := range elems {
		for e.Kind() == reflect.Ptr {
			if e.IsNil() {
				break
			}
			e = e.Elem()
		}
		if e.Kind() != reflect.Struct || !e.CanAddr() {
			continue
		}
		idField := e.FieldByName("Id")
		if !idField.IsValid() {
			// 内嵌 IdModel
			if im := e.FieldByName("IdModel"); im.IsValid() {
				idField = im.FieldByName("Id")
			}
		}
		if !idField.IsValid() || idField.Kind() != reflect.Uint || !idField.CanAddr() {
			continue
		}
		out = append(out, &gapFillTarget{Id: idField.Addr().Interface().(*uint)})
	}
	return out
}
