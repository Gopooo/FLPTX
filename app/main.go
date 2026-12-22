// Command app is FLPTX for Windows, macOS and Linux: the window is a web page shown by the
// system's web view (Wails), the conversion is the same Go code as the Windows program.
package main

import (
	"embed"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/icon_256.png
var icon []byte

// version is set at build time: -ldflags "-X main.version=0.6.0"
var version = "dev"

func main() {
	app := newApp()
	err := wails.Run(&options.App{
		Title:            "FLPTX " + version,
		Width:            1280,
		Height:           860,
		WindowStartState: options.Maximised,
		MinWidth:         760,
		MinHeight:        640,
		BackgroundColour: &options.RGBA{R: 15, G: 17, B: 21, A: 255},
		AssetServer:      &assetserver.Options{Assets: assets},
		OnStartup:        app.startup,
		OnDomReady:       app.domReady,
		OnBeforeClose:    app.beforeClose,
		Bind:             []interface{}{app},
		DragAndDrop:      &options.DragAndDrop{EnableFileDrop: true},
		Windows:          &windows.Options{Theme: windows.Dark},
		Linux:            &linux.Options{Icon: icon, ProgramName: "FLPTX"},
		Mac: &mac.Options{
			TitleBar:   mac.TitleBarDefault(),
			Appearance: mac.NSAppearanceNameDarkAqua,
			About:      &mac.AboutInfo{Title: "FLPTX " + version, Message: "Pro Tools sessions to FL Studio.\nBased on ptx-to-flp by alengaa (MIT License)."},
		},
	})
	if err != nil {
		println("Error:", err.Error())
	}
}
