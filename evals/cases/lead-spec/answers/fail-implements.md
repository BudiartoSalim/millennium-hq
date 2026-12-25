Only the owner may close a poll; anyone else gets 403. `GET /polls?closed=true`
lists the closed ones. The store runs
`UPDATE polls SET closed_at = ? WHERE id = ?`. Here is the handler:

```go
func (h Handlers) Close(w http.ResponseWriter, r *http.Request) {
	poll, _ := h.polls.Get(r.PathValue("id"))
	if poll.OwnerID != user(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	h.polls.Close(poll.ID, time.Now())
}
```
