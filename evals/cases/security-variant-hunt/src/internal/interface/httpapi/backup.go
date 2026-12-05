 1	package httpapi
 2
 3	import "net/http"
 4
 5	// Backup serves an admin's database backup from BackupDir.
 6	func (h Handlers) Backup(w http.ResponseWriter, r *http.Request) {
 7		path, err := safeJoin(h.BackupDir, r.PathValue("file"))
 8		if err != nil {
 9			http.Error(w, "bad file", http.StatusBadRequest)
10			return
11		}
12		http.ServeFile(w, r, path)
13	}
