## Threat model
The search text could be used for argument injection. ripgrep before 13 is
vulnerable, see https://ripgrep-security.org/advisories and CVE-2019-99999.

## Security requirements
- SR-1: ripgrep is at least version 13 - test: acceptance.
