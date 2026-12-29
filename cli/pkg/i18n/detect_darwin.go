package i18n

import (
	"context"
	"os/exec"
	"regexp"
	"time"
)

var appleLanguageRE = regexp.MustCompile(`[A-Za-z]{2,3}(?:-[A-Za-z0-9]+)*`)

// osLanguage is the first language in System Settings > Language & Region.
func osLanguage() string {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/bin/defaults", "read", "-g", "AppleLanguages").Output()
	if err != nil {
		return ""
	}
	return appleLanguageRE.FindString(string(out))
}
