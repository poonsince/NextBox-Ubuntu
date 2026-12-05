package app

// Starting the window. The Wails options live here because they hand the
// App's unexported lifecycle methods to Wails: exported ones would be bound
// to the UI as well.

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"nextbox/internal/sys"
	"os"
	"runtime"
	"strings"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

// This key scopes a GUI controller to a desktop session. It is not an
// authorization identity: the service independently verifies D-Bus/logind.
func instanceID() string {
	const base = "nextbox-7d0f3c4e-single-instance"
	if runtime.GOOS != "linux" {
		return base
	}
	display := strings.TrimSuffix(os.Getenv("DISPLAY"), ".0")
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d\x00%s\x00%s", os.Getuid(), os.Getenv("XDG_SESSION_ID"), display)))
	return fmt.Sprintf("%s-%x", base, sum[:12])
}

// Run shows the window (or only the tray with startMinimised, when started
// by Windows) and returns when NextBox quits. assets is the built UI.
func Run(assets fs.FS, startMinimised bool) error {
	if runtime.GOOS == "linux" && sys.IsElevated() {
		return errors.New("NextBox GUI must run as an ordinary desktop user; use the authorized service for TUN")
	}
	app := NewApp()
	if err := app.preparePaths(); err != nil {
		return err
	}
	// WebKit's DMA-BUF renderer fails with VMware's non-accelerated X11
	// driver. Keep an explicit user override; the CPU renderer retains UI
	// functionality on the supported desktop baseline.
	if runtime.GOOS == "linux" {
		if _, configured := os.LookupEnv("WEBKIT_DISABLE_DMABUF_RENDERER"); !configured {
			os.Setenv("WEBKIT_DISABLE_DMABUF_RENDERER", "1")
		}
	}
	app.autoStarted = startMinimised
	return wails.Run(&options.App{
		Title:            "NextBox",
		Width:            1080,
		Height:           680,
		MinWidth:         920,
		MinHeight:        620,
		Frameless:        true,
		StartHidden:      startMinimised && runtime.GOOS == "windows",
		BackgroundColour: &options.RGBA{R: 250, G: 241, B: 246, A: 255},
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		OnStartup:     app.startup,
		OnBeforeClose: app.beforeClose,
		OnShutdown:    app.shutdown,
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               instanceID(),
			OnSecondInstanceLaunch: app.onSecondInstance,
		},
		Bind: []interface{}{app},
		Windows: &windows.Options{
			Theme: windows.SystemDefault,
		},
	})
}

// ServiceHelper is what NextBox.exe does when started as administrator to
// install or remove the NextBox service (see serviceHelper); it returns the
// exit code.
func ServiceHelper(args []string) int { return serviceHelper(args) }
