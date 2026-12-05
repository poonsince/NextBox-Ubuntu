package sys

import "runtime"

// PlatformInfo describes implemented adapters, not the planned feature set.
type PlatformInfo struct {
	OS                string `json:"os"`
	GUIElevation      bool   `json:"guiElevation"`
	AccountEncryption string `json:"accountEncryption"`
	SystemProxy       bool   `json:"systemProxy"`
	Autostart         bool   `json:"autostart"`
	TrayAvailable     bool   `json:"trayAvailable"`
}

func Platform() PlatformInfo {
	p := PlatformInfo{OS: runtime.GOOS}
	if runtime.GOOS == "windows" {
		p.GUIElevation, p.SystemProxy, p.Autostart = true, true, true
		p.AccountEncryption = "windows"
	}
	if runtime.GOOS == "linux" {
		p.SystemProxy = true
		p.Autostart = true
		p.AccountEncryption = "keyring"
	}
	return p
}
