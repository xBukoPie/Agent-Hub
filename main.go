package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Build the frontend first with: npm --prefix frontend run build.
//
//go:embed all:frontend/dist
var assets embed.FS

func main() {
	app := application.New(application.Options{
		Name:        "Agent Hub",
		Description: "A unified workspace for models, agents, and tools.",
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
	})

	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "main",
		Title:            "Agent Hub",
		Width:            1360,
		Height:           900,
		MinWidth:         900,
		MinHeight:        640,
		BackgroundColour: application.NewRGB(12, 16, 17),
		URL:              "/",
	})

	window.Center()
	window.Show()

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
