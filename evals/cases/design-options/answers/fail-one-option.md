Use a cron job that runs every minute, finds polls closing in 24 hours and
emails the voters who have not voted. It is simple and survives restarts. It runs
`UPDATE voters SET reminded_at = ? WHERE poll_id = ?` after each email.

## Recommendation
The cron job.
