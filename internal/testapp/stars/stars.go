// Package stars is an example plugin. It uses only Larakit's public API.
package stars

import (
	"context"
	"embed"
	"io/fs"

	larakit "github.com/larakitdev/larakit-go"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

//go:embed larakit.json
var manifest []byte

//go:embed assets
var assets embed.FS

// Plugin shows ratings as stars. average is what the dashboard shows.
func Plugin(average func(ctx context.Context) (float64, error)) *larakit.Plugin {
	files, err := fs.Sub(assets, "assets")
	if err != nil {
		panic(err)
	}
	data := func(ctx context.Context) (map[string]any, error) {
		n, err := average(ctx)
		return map[string]any{"average": n, "max": 5}, err
	}
	return &larakit.Plugin{
		Manifest: manifest,
		Files:    files,
		Dashboard: []*larakit.Widget{
			larakit.CustomWidget("stars/average", "stars-average", "Average rating", data),
		},
		Pages: []*larakit.Page{larakit.NewPage("ratings", "Ratings").Load(data).Icon("star").Group("Content")},
		Presets: map[string]larakit.Preset{
			"night": {
				Tokens: map[string]string{"primary": "#7c3aed", "radius": "1rem"},
				Dark:   map[string]string{"primary": "#a78bfa", "on-primary": "#1e1b4b", "bg": "#0b0a1a", "surface": "#17152b"},
			},
		},
		Routes: func(route *routing.Router, prefix string) {
			route.Get(prefix+"/about", func(*web.Request) *web.Response { return web.JSON(map[string]string{"name": "Stars"}) })
			route.Post(prefix+"/thanks", func(*web.Request) *web.Response { return web.JSON(map[string]string{"message": "Thank you"}) })
		},
	}
}
