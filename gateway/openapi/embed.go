package openapi

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed openapi.json
var JSON []byte

//go:embed swagger-ui/*
var ui embed.FS

// UI serves the bundled Swagger UI assets without an external CDN.
func UI() http.Handler {
	files, err := fs.Sub(ui, "swagger-ui")
	if err != nil {
		panic(err)
	}
	return http.FileServer(http.FS(files))
}
