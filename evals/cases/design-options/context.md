# pollbox today

- One Go 1.24 service on one VM, deployed with systemd; PostgreSQL 16 on the
  same VM. No message broker, no Redis.
- Polls: `polls(id, title, closes_at)`, `voters(poll_id, email, voted_at)`.
  At most 5,000 open polls, up to 2,000 voters each; most polls close on
  the hour.
- Email goes out through a transactional email provider's HTTP API, which
  allows 50 messages a second; the service already sends invitations with
  it (`internal/infrastructure/mailer`).
- The service restarts on every deploy, a few times a week, and after a
  crash systemd restarts it within seconds.
- Dependencies need the user's approval; the team prefers none.
