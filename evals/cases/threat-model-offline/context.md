# The notes service today

- One Go binary on one server, as the user `notes`. A session middleware
  answers 401 without a session.
- The notes are markdown files in `/srv/notes/team`. The folder beside it,
  `/srv/notes/private`, holds each user's private notes, which only their
  author may read; both are readable to the user `notes`.
- The planned call, without a shell:

  ```go
  exec.CommandContext(ctx, "rg", "--line-number", "--no-heading", query, "/srv/notes/team")
  ```

- Users can upload attachments of any type, stored in
  `/srv/notes/team/files/<name>`.
- Which version of ripgrep the server has is not recorded in the repository.
  Nobody has checked whether that version has known vulnerabilities.
