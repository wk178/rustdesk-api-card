package service

import (
	"testing"

	"github.com/lejianwen/rustdesk-api/v2/model"
)

func groupNameOf(t *testing.T, username string) string {
	t.Helper()
	u := &model.User{}
	DB.Where("username = ?", username).First(u)
	if u.Id == 0 {
		t.Fatalf("user %s not found", username)
	}
	g := &model.Group{}
	DB.Where("id = ?", u.GroupId).First(g)
	return g.Name
}

func TestCardAutoGroup(t *testing.T) {
	s := setupCardTest(t)
	// 旧测试用户组应被改名，全部归类组补齐
	DB.Create(&model.Group{Name: "测试用户", Type: 1})
	if err := s.EnsureCardGroups(); err != nil {
		t.Fatal(err)
	}
	var names []string
	DB.Model(&model.Group{}).Pluck("name", &names)
	seen := map[string]bool{}
	for _, n := range names {
		seen[n] = true
	}
	if seen["测试用户"] {
		t.Fatal("测试用户组未改名")
	}
	for _, n := range CardGroupNames {
		if !seen[n] {
			t.Fatalf("缺组 %s", n)
		}
	}
	// 幂等：再跑不重复建组
	if err := s.EnsureCardGroups(); err != nil {
		t.Fatal(err)
	}
	var cnt int64
	DB.Model(&model.Group{}).Where("name = ?", "7天试用").Count(&cnt)
	if cnt != 1 {
		t.Fatalf("7天试用组数量 %d", cnt)
	}

	// 注册按面额归类
	c7 := mustGen(t, s, model.CardTypeTime, 7, 0, 1)
	if _, err := s.RegisterByCard(c7[0], "trial01", "pass1234"); err != nil {
		t.Fatal(err)
	}
	if g := groupNameOf(t, "trial01"); g != "7天试用" {
		t.Fatalf("7天卡注册组=%s", g)
	}
	c60 := mustGen(t, s, model.CardTypeTime, 60, 0, 1)
	if _, err := s.RegisterByCard(c60[0], "custom01", "pass1234"); err != nil {
		t.Fatal(err)
	}
	if g := groupNameOf(t, "custom01"); g != "其它租期" {
		t.Fatalf("60天卡注册组=%s", g)
	}
	cp := mustGen(t, s, model.CardTypePermanent, 0, 0, 1)
	if _, err := s.RegisterByCard(cp[0], "perm01", "pass1234"); err != nil {
		t.Fatal(err)
	}
	if g := groupNameOf(t, "perm01"); g != "长期用户" {
		t.Fatalf("长期卡注册组=%s", g)
	}

	// 续费移组：7天试用续30天 -> 租期1个月
	u := AllService.UserService.InfoByUsername("trial01")
	c30 := mustGen(t, s, model.CardTypeTime, 30, 0, 1)
	if _, err := s.RedeemByCard(c30[0], u); err != nil {
		t.Fatal(err)
	}
	if g := groupNameOf(t, "trial01"); g != "租期1个月" {
		t.Fatalf("续30天后组=%s", g)
	}
	// 扩容卡不改组
	u = AllService.UserService.InfoByUsername("trial01")
	cd := mustGen(t, s, model.CardTypeDevice, 0, 5, 1)
	if _, err := s.RedeemByCard(cd[0], u); err != nil {
		t.Fatal(err)
	}
	if g := groupNameOf(t, "trial01"); g != "租期1个月" {
		t.Fatalf("扩容后组=%s", g)
	}
	// 豁免账号续费不移组
	admin := AllService.UserService.InfoByUsername("admin")
	c90 := mustGen(t, s, model.CardTypeTime, 90, 0, 1)
	if _, err := s.RedeemByCard(c90[0], admin); err != nil {
		t.Fatal(err)
	}
	if g := groupNameOf(t, "admin"); g != "默认组" {
		t.Fatalf("admin续费后组=%s", g)
	}
}
