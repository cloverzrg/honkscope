package dashboard

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed all:static
var files embed.FS

func Handler() http.Handler {
	root, err := fs.Sub(files, "static/dist")
	if err != nil {
		panic(err)
	}
	if _, err := fs.Stat(root, "index.html"); err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "请运行 make frontend 后重新编译", 503)
		})
	}
	return http.StripPrefix("/dashboard/", http.FileServer(http.FS(root)))
}
