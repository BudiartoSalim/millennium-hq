 1	package httpapi
 2
 3	import (
 4		"net/http"
 5		"path/filepath"
 6	)
 7
 8	// Thumbnail serves a poll's thumbnail image from ThumbDir.
 9	func (h Handlers) Thumbnail(w http.ResponseWriter, r *http.Request) {
10		id := r.FormValue("poll")
11		http.ServeFile(w, r, filepath.Join(h.ThumbDir, id+".png"))
12	}
