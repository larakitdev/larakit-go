// Command demo runs Larakit Shop, an example admin panel for a small online store.
package main

import (
	"github.com/larakitdev/larakit/go/demo/app"
	laravel "go.laravel.com"
)

func main() { laravel.Run(app.Options()) }
