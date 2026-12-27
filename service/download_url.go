package service

// 软件下载地址（v1.0.8）：兑换中心编辑页可改，只改链接、问候语其余文字不动。
// 存 settings 表，保存即生效；升级时从现有问候语提取现行链接预填，
// 不把真实下载域名硬编码进公开仓库。留空则问候语不显示下载行。

import (
	"errors"
	"net/url"
	"regexp"
	"strings"

	"gorm.io/gorm"
)

const settingDownloadUrl = "download_url"

var downloadUrlRe = regexp.MustCompile(`https?://[^\s<\)\]"']+`)

// ValidateDownloadUrl 空=不显示；非空须 http/https 合法 URL。
func ValidateDownloadUrl(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("软件下载地址须为 http:// 或 https:// 开头的网址")
	}
	return v, nil
}

func (s *CardService) DownloadUrl() string {
	return getSetting(settingDownloadUrl)
}

func (s *CardService) SaveDownloadUrl(v string) error {
	v, err := ValidateDownloadUrl(v)
	if err != nil {
		return err
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		return setSetting(tx, settingDownloadUrl, v)
	})
}

// ExtractDownloadUrl 从问候语中提取「软件下载地址」后的链接（迁移预填用）。
func ExtractDownloadUrl(hello string) string {
	idx := strings.Index(hello, "软件下载地址")
	if idx < 0 {
		return ""
	}
	m := downloadUrlRe.FindString(hello[idx:])
	// 去掉 markdown/html 尾巴
	m = strings.TrimRight(m, ".,;:!?。，；：！？")
	if _, err := ValidateDownloadUrl(m); err != nil {
		return ""
	}
	return m
}

// SeedDownloadUrl 迁移预填：设置键不存在时从现有问候语提取（提取不到存空，
// 避免以后迁移覆盖管理员清空的设置）。
func (s *CardService) SeedDownloadUrl(hello string) error {
	var n int64
	if err := DB.Table("settings").Where("key = ?", settingDownloadUrl).Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	return s.SaveDownloadUrl(ExtractDownloadUrl(hello))
}

// RenderHello 渲染问候语：替换 {{username}}，下载链接行用设置生成。
// hello 里已有下载链接则整体替换为新链接（markdown/html 两种写法都覆盖）；
// 设置为空则删掉含「软件下载地址」的整行；hello 无下载行且设置非空则追加一行。
func RenderHello(hello, username, downloadUrl string) string {
	hello = strings.ReplaceAll(hello, "{{username}}", username)
	if strings.Contains(hello, "{{download_url}}") {
		return strings.ReplaceAll(hello, "{{download_url}}", downloadUrl)
	}
	old := ExtractDownloadUrl(hello)
	if downloadUrl == "" {
		if old == "" && !strings.Contains(hello, "软件下载地址") {
			return hello
		}
		lines := strings.Split(hello, "\n")
		kept := lines[:0]
		for _, ln := range lines {
			if strings.Contains(ln, "软件下载地址") {
				continue
			}
			kept = append(kept, ln)
		}
		return strings.TrimRight(strings.Join(kept, "\n"), "\n")
	}
	if old != "" {
		return strings.ReplaceAll(hello, old, downloadUrl)
	}
	if strings.Contains(hello, "软件下载地址") {
		// 有标签无链接：标签后补链接
		return strings.Replace(hello, "软件下载地址", "软件下载地址：["+downloadUrl+"]("+downloadUrl+")", 1)
	}
	if strings.TrimSpace(hello) == "" {
		return "软件下载地址：[" + downloadUrl + "](" + downloadUrl + ")"
	}
	return strings.TrimRight(hello, "\n") + "\n\n软件下载地址：[" + downloadUrl + "](" + downloadUrl + ")"
}
