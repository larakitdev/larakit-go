package main

import (
	"github.com/larakitdev/larakit-go/internal/testapp/app"
	laravel "go.laravel.com"
)

func main() { laravel.Run(app.Options()) }
