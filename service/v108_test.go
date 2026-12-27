package service

// v1.0.8 改造测试：ID 填空缺、删除连带、收款码、下载链接。

import (
	"encoding/base64"
	"fmt"
	"strings"
	"sync"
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

func setupV108(t *testing.T) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	err = db.AutoMigrate(&model.User{}, &model.Group{}, &model.DeviceGroup{},
		&model.UserToken{}, &model.Tag{}, &model.AddressBook{}, &model.Peer{},
		&model.AddressBookCollection{}, &model.AddressBookCollectionRule{},
		&model.ShareRecord{}, &model.LoginLog{}, &model.AuditConn{}, &model.AuditFile{},
		&model.Oauth{}, &model.UserThird{}, &model.Card{}, &model.DeviceBinding{},
		&model.CardLog{}, &model.Setting{}, &model.PayQr{})
	if err != nil {
		t.Fatal(err)
	}
	New(&config.Config{}, db, log.New(), jwt.NewJwt("", 0), lock.NewLocal())
	db.Create(&model.Group{Name: "默认组", Type: model.GroupTypeDefault})
	db.Create(&model.Group{Name: "共享组", Type: model.GroupTypeShare})
	isAdmin := true
	db.Create(&model.User{Username: "admin", IsAdmin: &isAdmin,
		Status: model.COMMON_STATUS_ENABLE, GroupId: 1, DeviceLimit: 0})
}

const png1x1 = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8Xw8AAwMCAO+ip1sAAAAASUVORK5CYII="

func TestGapFillAllTables(t *testing.T) {
	setupV108(t)
	check := func(name string, create func() uint, del func(uint)) {
		t.Helper()
		a, b, c := create(), create(), create()
		if !(a < b && b < c) {
			t.Fatalf("%s ids %d %d %d not ascending", name, a, b, c)
		}
		del(b)
		if got := create(); got != b {
			t.Fatalf("%s gap fill got %d want %d", name, got, b)
		}
	}
	seq := 0
	next := func() int { seq++; return seq }
	check("user", func() uint {
		u := &model.User{Username: fmt.Sprintf("u%d", next()), Status: 1, GroupId: 1}
		DB.Create(u)
		return u.Id
	}, func(id uint) { DB.Delete(&model.User{}, id) })
	check("group", func() uint {
		g := &model.Group{Name: fmt.Sprintf("g%d", next()), Type: 1}
		DB.Create(g)
		return g.Id
	}, func(id uint) { DB.Delete(&model.Group{}, id) })
	check("device_group", func() uint {
		g := &model.DeviceGroup{Name: fmt.Sprintf("dg%d", next())}
		DB.Create(g)
		return g.Id
	}, func(id uint) { DB.Delete(&model.DeviceGroup{}, id) })
	check("tag", func() uint {
		tg := &model.Tag{Name: fmt.Sprintf("t%d", next()), UserId: 1}
		DB.Create(tg)
		return tg.Id
	}, func(id uint) { DB.Delete(&model.Tag{}, id) })
	check("collection", func() uint {
		c := &model.AddressBookCollection{Name: fmt.Sprintf("c%d", next()), UserId: 1}
		DB.Create(c)
		return c.Id
	}, func(id uint) { DB.Delete(&model.AddressBookCollection{}, id) })
	check("share", func() uint {
		s := &model.ShareRecord{UserId: 1, PeerId: "p", ShareToken: fmt.Sprintf("s%d", next())}
		DB.Create(s)
		return s.Id
	}, func(id uint) { DB.Delete(&model.ShareRecord{}, id) })
	check("login_log", func() uint {
		l := &model.LoginLog{UserId: 1}
		DB.Create(l)
		return l.Id
	}, func(id uint) { DB.Delete(&model.LoginLog{}, id) })
	check("audit_conn", func() uint {
		a := &model.AuditConn{PeerId: "p"}
		DB.Create(a)
		return a.Id
	}, func(id uint) { DB.Delete(&model.AuditConn{}, id) })
	check("audit_file", func() uint {
		a := &model.AuditFile{PeerId: "p"}
		DB.Create(a)
		return a.Id
	}, func(id uint) { DB.Delete(&model.AuditFile{}, id) })
	check("user_token", func() uint {
		ut := &model.UserToken{UserId: 1, Token: fmt.Sprintf("tok%d", next()), ExpiredAt: time.Now().Add(time.Hour).Unix()}
		DB.Create(ut)
		return ut.Id
	}, func(id uint) { DB.Delete(&model.UserToken{}, id) })
	check("oauth", func() uint {
		o := &model.Oauth{Op: fmt.Sprintf("op%d", next())}
		DB.Create(o)
		return o.Id
	}, func(id uint) { DB.Delete(&model.Oauth{}, id) })
	check("pay_qr", func() uint {
		q := &model.PayQr{Name: "微信", Channel: "wechat", Enabled: true}
		if err := AllService.CardService.PayQrCreate(q, png1x1); err != nil {
			t.Fatal(err)
		}
		return q.Id
	}, func(id uint) { DB.Delete(&model.PayQr{}, id) })

	// 卡密内部 ID 不填空缺（行为不变，防卡密日志串号）
	var cardIds []uint
	for i := 0; i < 3; i++ {
		c := &model.Card{CodeHash: fmt.Sprintf("hash%d", next()), Status: model.CardStatusUnused}
		DB.Create(c)
		cardIds = append(cardIds, c.Id)
	}
	DB.Delete(&model.Card{}, cardIds[1])
	c := &model.Card{CodeHash: fmt.Sprintf("hash%d", next()), Status: model.CardStatusUnused}
	DB.Create(c)
	if c.Id == cardIds[1] {
		t.Fatalf("card id reused %d, want autoincrement", c.Id)
	}
	// 设备 peer row_id 不填空缺
	var peerIds []uint
	for i := 0; i < 3; i++ {
		p := &model.Peer{Id: fmt.Sprintf("peer%d", next())}
		DB.Create(p)
		peerIds = append(peerIds, p.RowId)
	}
	DB.Delete(&model.Peer{}, peerIds[1])
	p := &model.Peer{Id: fmt.Sprintf("peer%d", next())}
	DB.Create(p)
	if p.RowId == peerIds[1] {
		t.Fatalf("peer row_id reused %d, want autoincrement", p.RowId)
	}
}

func TestGapFillConcurrent(t *testing.T) {
	setupV108(t)
	var wg sync.WaitGroup
	ids := make(chan uint, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			u := &model.User{Username: fmt.Sprintf("cu%d", i), Status: 1, GroupId: 1}
			if err := DB.Create(u).Error; err != nil {
				t.Error(err)
				return
			}
			ids <- u.Id
		}(i)
	}
	wg.Wait()
	close(ids)
	seen := map[uint]bool{}
	for id := range ids {
		if seen[id] {
			t.Fatalf("duplicate id %d", id)
		}
		seen[id] = true
	}
	if len(seen) != 20 {
		t.Fatalf("created %d want 20", len(seen))
	}
}

func TestDeleteUserCascadeAndIdReuse(t *testing.T) {
	setupV108(t)
	us := AllService.UserService
	victim := &model.User{Username: "victim", Status: 1, GroupId: 1, DeviceLimit: 5}
	DB.Create(victim)
	other := &model.User{Username: "other", Status: 1, GroupId: 1, DeviceLimit: 5}
	DB.Create(other)
	vid := victim.Id

	DB.Create(&model.UserToken{UserId: vid, Token: "vtok", ExpiredAt: time.Now().Add(time.Hour).Unix()})
	DB.Create(&model.LoginLog{UserId: vid, Uuid: "uuid-v", DeviceId: "111"})
	DB.Create(&model.DeviceBinding{UserId: vid, DeviceUuid: "uuid-v", Status: model.BindingStatusActive})
	coll := &model.AddressBookCollection{UserId: vid, Name: "我的地址簿"}
	DB.Create(coll)
	DB.Create(&model.AddressBook{Id: "111", UserId: vid, CollectionId: coll.Id})
	DB.Create(&model.AddressBookCollectionRule{UserId: vid, CollectionId: coll.Id, Rule: 1, Type: 1, ToId: other.Id})
	DB.Create(&model.Tag{UserId: vid, CollectionId: coll.Id, Name: "家"})
	DB.Create(&model.ShareRecord{UserId: vid, PeerId: "111", ShareToken: "st"})
	DB.Create(&model.UserThird{UserId: vid})
	peer := &model.Peer{Id: "111", Uuid: "uuid-v", UserId: vid, Hostname: "PC-V"}
	DB.Create(peer)
	card := &model.Card{CodeHash: "usedhash", Status: model.CardStatusUsed, UserId: vid, UsedUsername: "victim"}
	DB.Create(card)
	DB.Create(&model.CardLog{Action: "redeem", UserId: vid, CardId: card.Id})

	if err := us.Delete(victim); err != nil {
		t.Fatal(err)
	}
	count := func(m interface{}, where string, args ...interface{}) int64 {
		var n int64
		DB.Model(m).Where(where, args...).Count(&n)
		return n
	}
	for name, n := range map[string]int64{
		"token":   count(&model.UserToken{}, "user_id = ?", vid),
		"log":     count(&model.LoginLog{}, "user_id = ?", vid),
		"binding": count(&model.DeviceBinding{}, "user_id = ?", vid),
		"ab":      count(&model.AddressBook{}, "user_id = ?", vid),
		"coll":    count(&model.AddressBookCollection{}, "user_id = ?", vid),
		"rule":    count(&model.AddressBookCollectionRule{}, "user_id = ?", vid),
		"tag":     count(&model.Tag{}, "user_id = ?", vid),
		"share":   count(&model.ShareRecord{}, "user_id = ?", vid),
		"third":   count(&model.UserThird{}, "user_id = ?", vid),
	} {
		if n != 0 {
			t.Fatalf("%s remains %d after user delete", name, n)
		}
	}
	p2 := &model.Peer{}
	DB.Where("row_id = ?", peer.RowId).First(p2)
	if p2.UserId != 0 {
		t.Fatalf("peer user_id=%d want 0 (unlinked not deleted)", p2.UserId)
	}
	c2 := &model.Card{}
	DB.Where("id = ?", card.Id).First(c2)
	if c2.UserId != 0 || c2.UsedUsername != "victim" || c2.Status != model.CardStatusUsed {
		t.Fatalf("card after delete: %+v", c2)
	}
	if n := count(&model.CardLog{}, "card_id = ? AND user_id = 0", card.Id); n != 1 {
		t.Fatalf("card log retained with user_id cleared: %d", n)
	}
	// 新用户复用 ID，不继承 token/绑定/日志
	nu := &model.User{Username: "newbie", Status: 1, GroupId: 1, DeviceLimit: 5}
	DB.Create(nu)
	if nu.Id != vid {
		t.Fatalf("new user id=%d want reused %d", nu.Id, vid)
	}
	if n := count(&model.UserToken{}, "user_id = ?", nu.Id); n != 0 {
		t.Fatalf("new user inherited %d tokens", n)
	}
	if n := count(&model.DeviceBinding{}, "user_id = ?", nu.Id); n != 0 {
		t.Fatalf("new user inherited %d bindings", n)
	}
	if n := count(&model.LoginLog{}, "user_id = ?", nu.Id); n != 0 {
		t.Fatalf("new user inherited %d login logs", n)
	}
	// 最后一个管理员不许删
	admin := us.InfoByUsername("admin")
	if err := us.Delete(admin); err == nil {
		t.Fatal("last admin delete should fail")
	}
}

func TestDeleteGroupDeviceGroupTagCollection(t *testing.T) {
	setupV108(t)
	// 删群组：用户移默认组、规则删、系统组保护
	g := &model.Group{Name: "租期1个月", Type: 1}
	DB.Create(g)
	u := &model.User{Username: "gu", Status: 1, GroupId: g.Id}
	DB.Create(u)
	DB.Create(&model.AddressBookCollectionRule{UserId: 1, CollectionId: 9, Rule: 1, Type: 2, ToId: g.Id})
	if err := AllService.GroupService.Delete(&model.Group{IdModel: model.IdModel{Id: 1}}); err == nil {
		t.Fatal("default group delete should fail")
	}
	if err := AllService.GroupService.Delete(&model.Group{IdModel: model.IdModel{Id: 2}}); err == nil {
		t.Fatal("share group delete should fail")
	}
	if err := AllService.GroupService.Delete(g); err != nil {
		t.Fatal(err)
	}
	u2 := AllService.UserService.InfoById(u.Id)
	if u2.GroupId != 1 {
		t.Fatalf("user group=%d want default 1", u2.GroupId)
	}
	var rules int64
	DB.Model(&model.AddressBookCollectionRule{}).Where("type = 2 AND to_id = ?", g.Id).Count(&rules)
	if rules != 0 {
		t.Fatalf("group rules remain %d", rules)
	}

	// 删设备组清 peer group_id
	dg := &model.DeviceGroup{Name: "机房"}
	DB.Create(dg)
	peer := &model.Peer{Id: "222", GroupId: dg.Id}
	DB.Create(peer)
	if err := AllService.GroupService.DeviceGroupDelete(dg); err != nil {
		t.Fatal(err)
	}
	p2 := &model.Peer{}
	DB.Where("row_id = ?", peer.RowId).First(p2)
	if p2.GroupId != 0 {
		t.Fatalf("peer group_id=%d want 0", p2.GroupId)
	}

	// 删标签连带清同名（只清本人该地址簿）
	coll := &model.AddressBookCollection{UserId: u.Id, Name: "簿"}
	DB.Create(coll)
	tag := &model.Tag{UserId: u.Id, CollectionId: coll.Id, Name: "家"}
	DB.Create(tag)
	ab := &model.AddressBook{Id: "333", UserId: u.Id, CollectionId: coll.Id}
	ab.Tags = []byte(`["家","公司"]`)
	DB.Create(ab)
	abOther := &model.AddressBook{Id: "444", UserId: 1, CollectionId: coll.Id}
	abOther.Tags = []byte(`["家"]`)
	DB.Create(abOther)
	if err := AllService.TagService.Delete(tag); err != nil {
		t.Fatal(err)
	}
	var got model.AddressBook
	DB.Where("row_id = ?", ab.RowId).First(&got)
	if strings.Contains(got.Tags.String(), "家") || !strings.Contains(got.Tags.String(), "公司") {
		t.Fatalf("ab tags=%s want only 公司", got.Tags.String())
	}
	got = model.AddressBook{}
	DB.Where("row_id = ?", abOther.RowId).First(&got)
	if !strings.Contains(got.Tags.String(), "家") {
		t.Fatalf("other user ab tags touched: %s", got.Tags.String())
	}

	// 删地址簿名称连带条目/规则/标签
	tag2 := &model.Tag{UserId: u.Id, CollectionId: coll.Id, Name: "公司"}
	DB.Create(tag2)
	DB.Create(&model.AddressBookCollectionRule{UserId: u.Id, CollectionId: coll.Id, Rule: 1, Type: 1, ToId: 1})
	if err := AllService.AddressBookService.DeleteCollection(coll); err != nil {
		t.Fatal(err)
	}
	var n int64
	DB.Model(&model.Tag{}).Where("collection_id = ?", coll.Id).Count(&n)
	if n != 0 {
		t.Fatalf("collection tags remain %d", n)
	}
	DB.Model(&model.AddressBook{}).Where("collection_id = ?", coll.Id).Count(&n)
	if n != 0 {
		t.Fatalf("collection abs remain %d", n)
	}
	DB.Model(&model.AddressBookCollectionRule{}).Where("collection_id = ?", coll.Id).Count(&n)
	if n != 0 {
		t.Fatalf("collection rules remain %d", n)
	}
}

func TestPayQrCrudSeedPublic(t *testing.T) {
	setupV108(t)
	s := AllService.CardService
	// 种子导入
	if err := s.SeedPayQrs(); err != nil {
		t.Fatal(err)
	}
	pub := s.PayQrPublicList()
	if len(pub) != 2 || pub[0].Channel != "wechat" || pub[1].Channel != "alipay" {
		t.Fatalf("seed public=%+v", pub)
	}
	if len(pub[0].Image) == 0 || pub[0].ImageType != "image/png" {
		t.Fatal("seed image missing")
	}
	// 幂等
	if err := s.SeedPayQrs(); err != nil {
		t.Fatal(err)
	}
	if len(s.PayQrPublicList()) != 2 {
		t.Fatal("seed not idempotent")
	}
	// 新增 + 排序 + 停用隐藏
	q := &model.PayQr{Name: "微信2", Channel: "wechat", Enabled: true, Sort: 0}
	if err := s.PayQrCreate(q, png1x1); err != nil {
		t.Fatal(err)
	}
	pub = s.PayQrPublicList()
	if len(pub) != 3 || pub[0].Name != "微信2" {
		t.Fatalf("sort order wrong: %v", []string{pub[0].Name, pub[1].Name, pub[2].Name})
	}
	q.Enabled = false
	if err := s.PayQrUpdate(q, ""); err != nil {
		t.Fatal(err)
	}
	if len(s.PayQrPublicList()) != 2 {
		t.Fatal("disabled qr still public")
	}
	// 编辑换图
	if err := s.PayQrUpdate(q, png1x1); err != nil {
		t.Fatal(err)
	}
	// 校验：SVG 拒、超大拒、坏渠道拒
	svg := "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte("<svg onload=alert(1)></svg>"))
	if err := s.PayQrCreate(&model.PayQr{Name: "x", Channel: "wechat"}, svg); err == nil {
		t.Fatal("svg should be rejected")
	}
	big := make([]byte, PayQrImageMaxBytes+1)
	copy(big, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	bigUrl := "data:image/png;base64," + base64.StdEncoding.EncodeToString(big)
	if err := s.PayQrCreate(&model.PayQr{Name: "x", Channel: "wechat"}, bigUrl); err == nil {
		t.Fatal("oversize should be rejected")
	}
	if err := s.PayQrCreate(&model.PayQr{Name: "x", Channel: "bitcoin"}, png1x1); err == nil {
		t.Fatal("bad channel should be rejected")
	}
	// 删除
	if err := s.PayQrDelete(q.Id); err != nil {
		t.Fatal(err)
	}
	if s.PayQrInfo(q.Id).Id != 0 {
		t.Fatal("qr not deleted")
	}
}

func TestDownloadUrl(t *testing.T) {
	setupV108(t)
	s := AllService.CardService
	hello := "你好 {{username}}，欢迎使用\n软件下载地址：[https://old.example.com](https://old.example.com)"
	if got := ExtractDownloadUrl(hello); got != "https://old.example.com" {
		t.Fatalf("extract=%q", got)
	}
	if err := s.SeedDownloadUrl(hello); err != nil {
		t.Fatal(err)
	}
	if s.DownloadUrl() != "https://old.example.com" {
		t.Fatalf("seeded=%q", s.DownloadUrl())
	}
	// 保存新链接，问候语渲染替换
	if err := s.SaveDownloadUrl("https://new.example.com/dl"); err != nil {
		t.Fatal(err)
	}
	out := RenderHello(hello, "bob", s.DownloadUrl())
	if !strings.Contains(out, "你好 bob") || !strings.Contains(out, "[https://new.example.com/dl](https://new.example.com/dl)") || strings.Contains(out, "old.example.com") {
		t.Fatalf("render=%q", out)
	}
	// 非法拦截
	if err := s.SaveDownloadUrl("javascript:alert(1)"); err == nil {
		t.Fatal("javascript url should be rejected")
	}
	if err := s.SaveDownloadUrl("ftp://x.example.com"); err == nil {
		t.Fatal("ftp url should be rejected")
	}
	// 清空不显示下载行
	if err := s.SaveDownloadUrl(""); err != nil {
		t.Fatal(err)
	}
	out = RenderHello(hello, "bob", s.DownloadUrl())
	if strings.Contains(out, "软件下载地址") {
		t.Fatalf("empty download still shows line: %q", out)
	}
	// 无下载行的问候语追加
	out = RenderHello("你好 {{username}}", "bob", "https://dl.example.com")
	if !strings.Contains(out, "软件下载地址：[https://dl.example.com](https://dl.example.com)") {
		t.Fatalf("append render=%q", out)
	}
}

func TestLoginLogSoftDeleteKept(t *testing.T) {
	setupV108(t)
	l := &model.LoginLog{UserId: 1, Client: "app"}
	DB.Create(l)
	// 普通用户删自己日志：假删，管理员仍可见（is_deleted=1）
	if err := AllService.LoginLogService.BatchSoftDelete(1, []uint{l.Id}); err != nil {
		t.Fatal(err)
	}
	var got model.LoginLog
	DB.Where("id = ?", l.Id).First(&got)
	if got.Id == 0 || got.IsDeleted != model.IsDeletedYes {
		t.Fatalf("soft delete state %+v", got)
	}
	// 管理员删：真删
	if err := AllService.LoginLogService.BatchDelete([]uint{l.Id}); err != nil {
		t.Fatal(err)
	}
	var n int64
	DB.Model(&model.LoginLog{}).Where("id = ?", l.Id).Count(&n)
	if n != 0 {
		t.Fatal("admin hard delete failed")
	}
}
