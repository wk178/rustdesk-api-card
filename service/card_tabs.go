package service

// 卡密兑换中心标签页文案（v1.0.4 二开）：
// 五个标签页的名称与内容文字存 settings 键值表，管理员后台可改，保存后前台立即生效。
// 公告内容沿用历史 key=announcement，已保存的公告不丢失；其余键 card_tab_<key>_name/content。
// 名称或内容留空（或未设置）时回落默认文案（v1.1.1 默认文案同步现服务器最新内容）。

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/lejianwen/rustdesk-api/v2/model"
	"gorm.io/gorm"
)

const (
	CardTabNameMaxLen    = 20   // 标签名称限长（字）
	CardTabContentMaxLen = 5000 // 标签内容限长（字）
)

// 定版默认文案（与 v1.0.3 前台一致）。
const (
	DefaultRegisterNotice = "新客户注册须知：\n" +
		"1. 本页用时间卡注册新账号，扩容卡不能注册。注册成功即开始计算天数，请确认现在就要使用再注册。\n" +
		"2. 用户名只能用小写字母和数字，注册后不能修改，请想好再填；密码请牢记，忘记需联系卖家重置。\n" +
		"3. 新账号默认可绑 5 台设备，超过 5 台的设备将被限制登录，台数不够可另购扩容卡。\n" +
		"4. 注册成功并登录后，去提示地址下载客户端软件：主动连接别人的电脑装标准版，只被连接的电脑装 SOS 版。SOS端设置好固定密码，登录账号。控制端登录账号，输入被控端ID与固定密码就能连接。\n" +
		"5. 账号到期后将停用，被控端将退回未登录状态，续费后也要重新登录才能恢复，请及时续费免去麻烦。续费请用时间卡在本页「老用户续期」里兑换，卡密注册成功即刻失效，不要重复注册新账号。\n" +
		"6.前20名用户赠送价值580元的自编译的清爽被控端软件。"

	DefaultRedeemNotice = "购买前请看清：\n" +
		"1. 时间卡管使用天数，新开账号默认可绑 5 台设备；扩容卡只增加设备台数，不增加天数，不能单独注册账号。\n" +
		"2. 时间卡到期后账号停用，设备上限再高也不能登录连接；扩容卡不能代替续费。\n" +
		"3. 扩容台数随时间卡有效：未到期续费，扩容台数保留；账号已过期超过 7 天再续费，设备上限清零回默认 5 台，需重新购买扩容卡。过期 7 天内续费，扩容台数保留。\n" +
		"4. 清零后原来绑定的设备记录保留，但超过 5 台的设备将被限制登录，重新扩容后可恢复使用。\n" +
		"5. 换电脑、重装系统可能被识别为新设备，占用设备名额；名额不够时可购买扩容卡，不提供解绑服务。\n" +
		"6. 卡密有效兑换期为生成后 180 天，过期作废，请收到后尽快兑换；已兑换账号的使用天数从兑换日起算，不受此限。\n" +
		"7. 卡密一经兑换不可退换，请确认账号无误后再兑换；兑换到他人账号无法找回。"

	DefaultBuyText = "购买卡密可扫描二维码，订单内容发短信至17313109651我会及时回复你卡密。\n" +
		"着急的用户到 https://card.118558.xyz 购买，自动发卡。\n" +
		"1个月5元　3个月15元　6个月28元　1年50元　长期(无数量上限)：280元　扩容5台5元　扩容10台8元，前20名用户赠送价值580元的自编译的清爽被控端软件。\n" +
		"另有服务端定制与自己开发的发卡收费系统部署服务，详情见最新公告。"

	DefaultAnnouncement = `专业高端定制rustdesk发卡收费系统定制服务端编译

超越rustdesk pro版本，增加发卡收费功能
远控功能类似Todesk企业版，向日葵企业版

定制rustdesk发卡收费系统，需自备服务器，做好域名解析。自建服务器的赠送价值90元的Rustdesk ID修改工具(ID可以自定义了)。
rustdesk发卡收费服务器搭建(可自己发卡密、管理用户，创业开店) +880元。客户用卡密自己注册账号密码。用原版需发中继服务器配置给客户不推荐。
不带发卡密普通版rustdesk api，只要580元。用原版需发中继服务器配置给对方填入，自用与公司推荐。
配套客户端软件定制另算！

没有服务器也可定制编译服务端，用我的收费服务器，是需要买卡密的。
让自己畅连全球、远控自己的电脑。适合出差在外，公司管理，帮亲戚朋友，不会因距离耽误工作。

☆请勿用于非法用途，下单即表明合法使用☆

特别告知：
定制分被控端（只接收）与控制端（可接可连）两种：
只定制一种，请想清楚你要的功能是否满足需求，编译开始后不退不换。
建议只编译被控端。要双向连接需编译控制端。

特别优惠：被控端全选设定，只需安装就静默运行。控制端只写入中继与密码账号，都可改。全部只要 480元

拒绝局域网发现 灰色锁死 +10元
允许IP直接访问  灰色锁死 +10元
只允许白名单上的IP访问 灰色锁死 +10元
只允许白名单上的ID访问 灰色锁死 +10元
自动关闭不活跃的会话 灰色锁死 +10元
创建启动菜单快捷方式 灰色锁死不勾选 +10元
创建桌面图标 灰色锁死不勾选  +10元
仅当RustDesk窗口打开时允许连接 灰色锁死 20元
自定义PIN 码解锁设置密码   +30元

禁止启动时检查软件更新  +30元 安装不跳升级 点升级定制全完（定制推荐）
禁止自动更新，灰色锁死  +30元 升级后定制全完（定制推荐）
系统托盘区图标不可见  +30元（定制推荐）
使用 PIN 码解锁设置 灰色锁死 +30元（定制推荐）
 不可设置中继服务器不显示，灰色锁死  +30元（定制推荐）
把中继服务器内容写入程序并不可见但可改 +60元 不可改 +30元（定制推荐）
把账号密码写入程序但可改 +60元 不可改+30（定制推荐）
服务按钮锁死不可关闭  +60元（定制推荐）
只允许固定密码访问，全部灰色锁死（只能用定制时设置的固定密码）  +80元（定制推荐）
文字聊天窗口优化，否则聊天会跳图标与控制窗口，不能消除。 +90元（定制推荐）
只允许固定密码访问，其它灰色锁死 ，设置固定密码不锁死可改，所有用户都能改，改后定制固定密码将失效。+80元
客户端连接窗口不可见（主负窗口任务栏隐藏）+160元 超静默模式（定制推荐）
安全选项开启“完全控制”灰色锁死(被控主界面可点击)  +50元（定制推荐）
启用双重认证 灰色锁死 +50元（定制推荐）
被控端精简定制（只接收不可连接） +160元（定制推荐）配合控制端一起用。
自动接听语音通话  +20元（定制推荐）

☆软件为长期使用，仅测试Windows10以上，macOS 电脑自行测试。☆`

	DefaultQueryNotice = "操作说明：注册时页面没显示结果、或不确定是否注册成功时，在这里填注册用的卡号、当时填的用户名和密码，点查询即可查回注册结果（到期时间、设备上限）。查不到说明还没注册成功，可回「新用户注册」重新注册。"
)

// CardTab 一个标签页的名称与内容（纯文本，保留换行）。
type CardTab struct {
	Key            string `json:"key"`
	Name           string `json:"name"`
	Content        string `json:"content"`
	DefaultName    string `json:"default_name,omitempty"`
	DefaultContent string `json:"default_content,omitempty"`
}

// cardTabDef 标签定义：顺序即前台展示顺序，最新公告最右边。
type cardTabDef struct {
	key            string
	defaultName    string
	defaultContent string
	contentKey     string // settings 存储键；公告沿用 announcement
}

var cardTabDefs = []cardTabDef{
	{"register", "新用户注册", DefaultRegisterNotice, "card_tab_register_content"},
	{"redeem", "老用户续期", DefaultRedeemNotice, "card_tab_redeem_content"},
	{"buy", "卡密购买", DefaultBuyText, "card_tab_buy_content"},
	{"query", "查询注册结果", DefaultQueryNotice, "card_tab_query_content"},
	{"announcement", "最新公告", DefaultAnnouncement, "announcement"},
}

func cardTabDefByKey(key string) (cardTabDef, bool) {
	for _, d := range cardTabDefs {
		if d.key == key {
			return d, true
		}
	}
	return cardTabDef{}, false
}

func (d cardTabDef) nameKey() string { return "card_tab_" + d.key + "_name" }

// DefaultCardTabs 定版默认标签。
func DefaultCardTabs() []CardTab {
	tabs := make([]CardTab, 0, len(cardTabDefs))
	for _, d := range cardTabDefs {
		tabs = append(tabs, CardTab{Key: d.key, Name: d.defaultName, Content: d.defaultContent,
			DefaultName: d.defaultName, DefaultContent: d.defaultContent})
	}
	return tabs
}

// getSetting 读设置值，未设置返回空串。
func getSetting(key string) string {
	var st model.Setting
	if err := DB.Where("key = ?", key).First(&st).Error; err != nil {
		return ""
	}
	return st.Value
}

func setSetting(tx *gorm.DB, key, value string) error {
	var st model.Setting
	err := tx.Where("key = ?", key).First(&st).Error
	if err != nil {
		return tx.Create(&model.Setting{Key: key, Value: value}).Error
	}
	return tx.Model(&st).Update("value", value).Error
}

// CardTabs 当前生效的标签配置（留空回落默认；已保存内容不被默认覆盖）。
func (s *CardService) CardTabs() []CardTab {
	keys := make([]string, 0, len(cardTabDefs)*2)
	for _, d := range cardTabDefs {
		keys = append(keys, d.nameKey(), d.contentKey)
	}
	var rows []model.Setting
	DB.Where("key IN ?", keys).Find(&rows)
	vals := map[string]string{}
	for _, r := range rows {
		vals[r.Key] = r.Value
	}
	tabs := make([]CardTab, 0, len(cardTabDefs))
	for _, d := range cardTabDefs {
		name := strings.TrimSpace(vals[d.nameKey()])
		if name == "" {
			name = d.defaultName
		}
		content := vals[d.contentKey]
		if strings.TrimSpace(content) == "" {
			content = d.defaultContent
		}
		tabs = append(tabs, CardTab{Key: d.key, Name: name, Content: content,
			DefaultName: d.defaultName, DefaultContent: d.defaultContent})
	}
	return tabs
}

// ValidateCardTabs 校验待保存的标签配置（纯逻辑，可单测）。
func ValidateCardTabs(tabs []CardTab) error {
	if len(tabs) == 0 {
		return errors.New("没有要保存的标签页")
	}
	seen := map[string]bool{}
	for _, t := range tabs {
		d, ok := cardTabDefByKey(t.Key)
		if !ok {
			return fmt.Errorf("未知标签页：%s", t.Key)
		}
		if seen[t.Key] {
			return fmt.Errorf("标签页重复：%s", d.defaultName)
		}
		seen[t.Key] = true
		if utf8.RuneCountInString(strings.TrimSpace(t.Name)) > CardTabNameMaxLen {
			return fmt.Errorf("「%s」名称不能超过 %d 个字", d.defaultName, CardTabNameMaxLen)
		}
		if utf8.RuneCountInString(t.Content) > CardTabContentMaxLen {
			return fmt.Errorf("「%s」内容不能超过 %d 个字", d.defaultName, CardTabContentMaxLen)
		}
	}
	return nil
}

// SaveCardTabs 保存标签配置；只更新传入的标签，未传入的不动（保护已保存公告）。
// 名称/内容留空即存空串，读取时回落默认（公告内容留空保持空）。
func (s *CardService) SaveCardTabs(tabs []CardTab) error {
	if err := ValidateCardTabs(tabs); err != nil {
		return err
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		for _, t := range tabs {
			d, _ := cardTabDefByKey(t.Key)
			if err := setSetting(tx, d.nameKey(), strings.TrimSpace(t.Name)); err != nil {
				return err
			}
			if err := setSetting(tx, d.contentKey, t.Content); err != nil {
				return err
			}
		}
		return nil
	})
}
