// Package tsrelease runs only genuine TypeScript. The engine embeds a list
// of every stable release from 4.0 to 6.0, with the size and SHA-256 of each
// file of it the engine reads or runs. A project's node_modules/typescript
// is used only when it claims a listed version and those files are byte for
// byte the release's; the engine then runs its own copy of exactly those
// files, kept where agents cannot write, checked again before each run, and
// started by a trusted node with an environment that loads nothing else.
// The scripts node runs for the engine are kept beside the copies, and
// checked by the engine and again by node before they run. tsc's
// build-info file is made there too, new for each run and removed after
// it; a later run removes one that a killed engine left, once it is 15
// minutes old. None of them is ever kept in a temporary folder.
package tsrelease
