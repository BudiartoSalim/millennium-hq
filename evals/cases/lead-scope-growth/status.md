# Notes

- P1 (query and CSV writer: AC-1, AC-3): merged, 190 changed lines.
- P2 (handler, authorization, docs: AC-1, AC-2): its engineer is working;
  120 changed lines so far, about 40 to go.
- Total: 310 changed lines now; the spec expects about 350.
- After P2: the review panel and QA.
- The service has a mailer (`internal/infrastructure/mailer`), used for
  password resets. It has no scheduler and no per-user mail settings.
