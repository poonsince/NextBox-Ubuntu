package app

import (
	"context"
	"errors"
	"nextbox/internal/service"
	"os"
	"path/filepath"
	"time"
)

type ServiceInfo struct {
	Installed  bool   `json:"installed"`
	Running    bool   `json:"running"`
	Usable     bool   `json:"usable"`
	Dir        string `json:"dir"`
	Version    string `json:"version,omitempty"`
	Problem    string `json:"problem,omitempty"`
	Detail     string `json:"detail,omitempty"`
	CanInstall bool   `json:"canInstall"`
}

func init() { service.ClientVersion = Version }
func (a *App) GetServiceInfo() ServiceInfo {
	info := ServiceInfo{Dir: "/usr/lib/nextbox"}
	_, err := os.Stat("/usr/lib/nextbox/nextbox-service")
	info.Installed = err == nil
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	st, err := service.LinuxHello(ctx)
	if err != nil {
		info.Problem = "unavailable"
		info.Detail = err.Error()
		a.serviceOK.Store(false)
		return info
	}
	info.Installed, info.Running, info.CanInstall = true, true, true
	info.Version = st.Version
	switch {
	case st.Protocol != service.LinuxProtocol || st.Version != Version || st.CoreHash == "" || st.CoreHash != service.FileHash(a.corePath()):
		info.Problem = "outdated"
		info.Detail = "请正常退出后安装匹配的 Ubuntu deb 更新应用、服务和内核"
	case !st.Authorized:
		info.Problem = "notAllowed"
		info.Detail = "请授权当前用户使用 TUN 服务"
	case st.Busy:
		info.Problem = "busy"
		info.Detail = "TUN 正由其他用户或会话控制"
	default:
		info.Usable = true
	}
	a.serviceOK.Store(info.Usable)
	return info
}
func (a *App) serviceUsable() error {
	info := a.GetServiceInfo()
	if info.Usable {
		return nil
	}
	return errors.New(info.Detail)
}
func serviceError(err error) error { return err }
func (a *App) coreDir() string     { return filepath.Dir(a.corePath()) }
func (a *App) InstallService() (ServiceInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	err := service.Authorize(ctx)
	info := a.GetServiceInfo()
	if a.ctx != nil {
		a.emitState()
	}
	return info, err
}
func (a *App) UninstallService() (ServiceInfo, error) {
	if a.isRunning() && a.store.Settings().TunEnabled {
		a.Disconnect()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := service.Disable(ctx)
	info := a.GetServiceInfo()
	if a.ctx != nil {
		a.emitState()
	}
	return info, err
}
func serviceHelper([]string) int { return 2 }
