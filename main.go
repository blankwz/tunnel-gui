package main

import (
	"embed"
	"os"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/appicon.png
var appIconPNG []byte

func main() {
	if handled, code := runCLI(os.Args[1:]); handled {
		os.Exit(code)
	}

	app := NewApp()

	err := wails.Run(&options.App{
		Title:            "Tunnel GUI — 可视化内网穿透",
		Width:            900,
		Height:           580,
		MinWidth:         780,
		MinHeight:        500,
		DisableResize:    false,
		BackgroundColour: &options.RGBA{R: 11, G: 17, B: 32, A: 1},
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		OnStartup:     app.startup,
		OnDomReady:    app.domReady,
		OnBeforeClose: app.beforeClose,
		OnShutdown:    app.shutdown,
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               "com.tunnel-gui.desktop.single-instance",
			OnSecondInstanceLaunch: app.onSecondInstanceLaunch,
		},
		Bind: []interface{}{
			app,
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			Theme:                windows.Dark,
		},
		Mac: &mac.Options{
			Appearance: mac.NSAppearanceNameDarkAqua,
			About: &mac.AboutInfo{
				Title:   "Tunnel GUI",
				Message: "Unified visual tunneling desktop app supporting Cloudflare & self-hosted FRP",
				Icon:    appIconPNG,
			},
		},
		Linux: &linux.Options{
			Icon: appIconPNG,
		},
	})
	if err != nil {
		println("Error:", err.Error())
	}
}
