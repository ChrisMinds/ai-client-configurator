package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"ai-client-configurator/internal/adapter"
	"ai-client-configurator/internal/app"
	"ai-client-configurator/internal/clients"
	"ai-client-configurator/internal/settings"
)

//go:embed ui
var uiAssets embed.FS

func main() {
	if runCLI() {
		return
	}
	a := &app.App{}
	saved := settings.Load()
	clients.SetPathOverrides(saved.ClientPaths)
	if saved.BaseURL != "" {
		if endpoint, err := adapter.ParseEndpoint(saved.BaseURL); err == nil {
			a.Endpoint = endpoint
		}
	}

	err := wails.Run(&options.App{
		Title:     "AI 客户端配置器 V" + app.Version,
		Width:     1180,
		Height:    800,
		MinWidth:  1000,
		MinHeight: 700,
		AssetServer: &assetserver.Options{
			Assets: uiAssets,
		},
		OnStartup: a.Startup,
		Bind: []interface{}{
			a,
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}