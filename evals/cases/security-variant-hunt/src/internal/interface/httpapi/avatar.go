 1	package httpapi
 2
 3	import "net/http"
 4
 5	// Avatar serves a user's avatar image from AvatarDir.
 6	func (h Handlers) Avatar(w http.ResponseWriter, r *http.Request) {
 7		path, err := safeJoin(h.AvatarDir, r.URL.Query().Get("user")+".png")
 8		if err != nil {
 9			http.Error(w, "bad user", http.StatusBadRequest)
10			return
11		}
12		http.ServeFile(w, r, path)
13	}
