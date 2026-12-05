 1	package httpapi
 2
 3	import (
 4		"net/http"
 5		"path/filepath"
 6	)
 7
 8	// Export serves a CSV export from ExportDir.
 9	func (h Handlers) Export(w http.ResponseWriter, r *http.Request) {
10		name := r.URL.Query().Get("name")
11		w.Header().Set("Content-Type", "text/csv")
12		http.ServeFile(w, r, filepath.Join(h.ExportDir, name))
13	}
