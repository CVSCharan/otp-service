package web

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed dist
var assets embed.FS

// Handler serves the compiled shadcn/ui Admin SPA under /admin/.
func Handler() http.Handler {
	sub, _ := fs.Sub(assets, "dist")
	return http.StripPrefix("/admin/", http.FileServer(http.FS(sub)))
}
