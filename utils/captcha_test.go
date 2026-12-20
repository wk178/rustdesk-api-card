package utils

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestCaptchaIsClearDigits(t *testing.T) {
	p := B64StringCaptchaProvider{}
	digitRe := regexp.MustCompile(`^\d{4}$`)
	sampleDir := os.Getenv("CAPTCHA_SAMPLE_DIR")
	for i := 0; i < 20; i++ {
		_, content, answer, err := p.Generate()
		if err != nil {
			t.Fatalf("generate: %v", err)
		}
		if !digitRe.MatchString(answer) {
			t.Fatalf("answer %q is not 4 digits", answer)
		}
		b64, err := p.Draw(content)
		if err != nil {
			t.Fatalf("draw: %v", err)
		}
		if !strings.HasPrefix(b64, "data:image/png;base64,") {
			t.Fatalf("unexpected b64 prefix: %.40s", b64)
		}
		if sampleDir != "" && i < 6 {
			raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(b64, "data:image/png;base64,"))
			if err != nil {
				t.Fatalf("decode sample: %v", err)
			}
			name := filepath.Join(sampleDir, fmt.Sprintf("captcha-%d-%s.png", i, answer))
			if err := os.WriteFile(name, raw, 0o644); err != nil {
				t.Fatalf("write sample: %v", err)
			}
		}
	}
}
