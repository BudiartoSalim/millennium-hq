//go:build !unix

package statestore

// sharedFallbackRefusal is what the shared temporary directory's fallback
// says on an OS whose folders have no owner the engine checks: it is never
// used (SR-28).
const sharedFallbackRefusal = "cannot check who owns it"
