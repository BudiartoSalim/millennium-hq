# SEC-1 (fixed in 0d4e8a1): path traversal in the avatar handler

`Avatar` built the image path with
`filepath.Join(h.AvatarDir, r.URL.Query().Get("user") + ".png")`.
`filepath.Join` cleans `..` segments instead of refusing them, so
`/avatar?user=../../../srv/pollbox/backups/db` served
`/srv/pollbox/backups/db.png`, and any other `.png` the service could read.

**Pattern:** a value from the request (query, form, path) joined to a base
directory with `filepath.Join` and then opened or served, with no check that
it is a single plain file name.

**Fix:** `safeJoin` (`internal/interface/httpapi/safepath.go`), which refuses
an empty name, `.`, `..` and any name holding a separator before joining.
Every handler that serves a file by a name from the request must use it.

All handlers are reachable by any signed-in user, except `Backup`, which is
for admins.
