package service

// 标签页文案测试：默认回落、自定义保存、公告兼容、校验限长。

import (
	"strings"
	"testing"

	"github.com/lejianwen/rustdesk-api/v2/model"
)

func setupCardTabsTest(t *testing.T) *CardService {
	t.Helper()
	s := setupCardTest(t)
	if err := DB.AutoMigrate(&model.Setting{}); err != nil {
		t.Fatal(err)
	}
	return s
}

func tabByKey(tabs []CardTab, key string) CardTab {
	for _, t := range tabs {
		if t.Key == key {
			return t
		}
	}
	return CardTab{}
}

func TestCardTabsDefaultsAndOrder(t *testing.T) {
	s := setupCardTabsTest(t)
	tabs := s.CardTabs()
	wantOrder := []string{"register", "redeem", "buy", "query", "announcement"}
	if len(tabs) != len(wantOrder) {
		t.Fatalf("tabs=%d want %d", len(tabs), len(wantOrder))
	}
	for i, k := range wantOrder {
		if tabs[i].Key != k {
			t.Fatalf("tabs[%d]=%s want %s（最新公告须最右边）", i, tabs[i].Key, k)
		}
	}
	if got := tabByKey(tabs, "register"); got.Name != "新用户注册" || got.Content != DefaultRegisterNotice {
		t.Fatalf("register default mismatch: %+v", got)
	}
	if got := tabByKey(tabs, "redeem"); got.Content != DefaultRedeemNotice {
		t.Fatalf("redeem default mismatch")
	}
	if got := tabByKey(tabs, "buy"); got.Content != DefaultBuyText {
		t.Fatalf("buy default mismatch")
	}
	if got := tabByKey(tabs, "query"); got.Name != "查询注册结果" || got.Content != DefaultQueryNotice {
		t.Fatalf("query default mismatch: %+v", got)
	}
	// 公告默认文案同步现服务器最新内容
	if got := tabByKey(tabs, "announcement"); got.Name != "最新公告" || got.Content != DefaultAnnouncement {
		t.Fatalf("announcement default mismatch: %+v", got)
	}
}

func TestCardTabsSaveCustomAndFallback(t *testing.T) {
	s := setupCardTabsTest(t)
	// 自定义名称+内容
	err := s.SaveCardTabs([]CardTab{
		{Key: "register", Name: "新人开户", Content: "自定义注册须知\n第二行"},
		{Key: "announcement", Name: "通知", Content: "今晚维护"},
	})
	if err != nil {
		t.Fatal(err)
	}
	tabs := s.CardTabs()
	if got := tabByKey(tabs, "register"); got.Name != "新人开户" || got.Content != "自定义注册须知\n第二行" {
		t.Fatalf("custom register not saved: %+v", got)
	}
	if got := tabByKey(tabs, "announcement"); got.Name != "通知" || got.Content != "今晚维护" {
		t.Fatalf("custom announcement not saved: %+v", got)
	}
	// 公告走历史 key，旧接口读得到
	if s.Announcement() != "今晚维护" {
		t.Fatalf("Announcement()=%q want 今晚维护", s.Announcement())
	}
	// 未传入的标签不动
	if got := tabByKey(tabs, "buy"); got.Content != DefaultBuyText {
		t.Fatalf("buy should stay default")
	}

	// 留空保存回落默认（公告内容留空保持空）
	err = s.SaveCardTabs([]CardTab{
		{Key: "register", Name: "  ", Content: ""},
		{Key: "announcement", Name: "", Content: ""},
	})
	if err != nil {
		t.Fatal(err)
	}
	tabs = s.CardTabs()
	if got := tabByKey(tabs, "register"); got.Name != "新用户注册" || got.Content != DefaultRegisterNotice {
		t.Fatalf("empty should fall back to default: %+v", got)
	}
	if got := tabByKey(tabs, "announcement"); got.Name != "最新公告" || got.Content != DefaultAnnouncement {
		t.Fatalf("announcement empty should fall back to default: %+v", got)
	}
}

func TestCardTabsAnnouncementCompat(t *testing.T) {
	s := setupCardTabsTest(t)
	// 历史已保存公告（旧接口写入）不丢失
	if err := s.SaveAnnouncement("旧公告内容"); err != nil {
		t.Fatal(err)
	}
	if got := tabByKey(s.CardTabs(), "announcement"); got.Content != "旧公告内容" {
		t.Fatalf("legacy announcement lost: %+v", got)
	}
	// 保存其它标签不冲掉公告
	if err := s.SaveCardTabs([]CardTab{{Key: "buy", Name: "购买", Content: "新购买文案"}}); err != nil {
		t.Fatal(err)
	}
	if s.Announcement() != "旧公告内容" {
		t.Fatalf("announcement overwritten: %q", s.Announcement())
	}
}

func TestValidateCardTabs(t *testing.T) {
	cases := []struct {
		name string
		tabs []CardTab
		ok   bool
	}{
		{"empty list", nil, false},
		{"unknown key", []CardTab{{Key: "nope", Name: "x"}}, false},
		{"duplicate", []CardTab{{Key: "buy"}, {Key: "buy"}}, false},
		{"name too long", []CardTab{{Key: "buy", Name: strings.Repeat("字", CardTabNameMaxLen+1)}}, false},
		{"name at limit", []CardTab{{Key: "buy", Name: strings.Repeat("字", CardTabNameMaxLen)}}, true},
		{"content too long", []CardTab{{Key: "buy", Content: strings.Repeat("字", CardTabContentMaxLen+1)}}, false},
		{"content at limit", []CardTab{{Key: "buy", Content: strings.Repeat("字", CardTabContentMaxLen)}}, true},
		{"empty name/content allowed (fallback)", []CardTab{{Key: "register"}}, true},
	}
	for _, c := range cases {
		err := ValidateCardTabs(c.tabs)
		if c.ok && err != nil {
			t.Errorf("%s: unexpected err %v", c.name, err)
		}
		if !c.ok && err == nil {
			t.Errorf("%s: want err, got nil", c.name)
		}
	}
}
