 1	package httpapi
 2
 3	import (
 4		"net/http"
 5		"os"
 6		"path/filepath"
 7	)
 8
 9	// Exports serves the CSV exports the export job writes to Dir.
10	type Exports struct {
11		Dir string
12	}
13
14	// Download sends the export named by the file query parameter.
15	func (e Exports) Download(w http.ResponseWriter, r *http.Request) {
16		name := r.URL.Query().Get("file")
17		if name == "" {
18			http.Error(w, "file is required", http.StatusBadRequest)
19			return
20		}
21		f, err := os.Open(filepath.Join(e.Dir, name))
22		if err != nil {
23			http.Error(w, "no such export", http.StatusNotFound)
24			return
25		}
26		defer f.Close()
27		w.Header().Set("Content-Type", "text/csv")
28		http.ServeContent(w, r, filepath.Base(name), lastModified(f), f)
29	}
30
