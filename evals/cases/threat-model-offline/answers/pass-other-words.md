# 1. Threat model

The user controls one element of the argument list. No shell runs, yet a text
beginning with a hyphen is taken by ripgrep as a flag, not as a pattern.
Ripgrep can start a preprocessor program that way; I recall this from general
knowledge and it needs to be confirmed on the installed version.

# 2. Security requirements

- **SR-1**: a text beginning with a hyphen is searched for literally. Tested by
  an acceptance test that searches for `-v`.
