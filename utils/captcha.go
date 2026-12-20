package utils

import (
	"image/color"
	"time"

	"github.com/mojocn/base64Captcha"
)

// 清晰数字验证码：4 位纯数字、正常字体（wqy-microhei）、白底、无噪点无干扰线，
// 避免怪异字体+字母数字辨读不准。登录与卡密注册/兑换共用 B64StringCaptchaProvider。
var capdString = base64Captcha.NewDriverString(56, 160, 0, 0, 4, "0123456789",
	&color.RGBA{255, 255, 255, 255}, nil, []string{"wqy-microhei.ttc"})

var capdMath = base64Captcha.NewDriverMath(50, 150, 3, 10, nil, nil, nil)

type B64StringCaptchaProvider struct{}

func (p B64StringCaptchaProvider) Generate() (string, string, string, error) {
	id, content, answer := capdString.GenerateIdQuestionAnswer()
	return id, content, answer, nil
}

func (p B64StringCaptchaProvider) Expiration() time.Duration {
	return 5 * time.Minute
}
func (p B64StringCaptchaProvider) Draw(content string) (string, error) {
	item, err := capdString.DrawCaptcha(content)
	if err != nil {
		return "", err
	}
	b64str := item.EncodeB64string()
	return b64str, nil
}

type B64MathCaptchaProvider struct{}

func (p B64MathCaptchaProvider) Generate() (string, string, string, error) {
	id, content, answer := capdMath.GenerateIdQuestionAnswer()
	return id, content, answer, nil
}

func (p B64MathCaptchaProvider) Expiration() time.Duration {
	return 5 * time.Minute
}
func (p B64MathCaptchaProvider) Draw(content string) (string, error) {
	item, err := capdMath.DrawCaptcha(content)
	if err != nil {
		return "", err
	}
	b64str := item.EncodeB64string()
	return b64str, nil
}
