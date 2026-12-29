//go:build !darwin && !windows

package i18n

// osLanguage: elsewhere the locale variables are the setting.
func osLanguage() string { return "" }
