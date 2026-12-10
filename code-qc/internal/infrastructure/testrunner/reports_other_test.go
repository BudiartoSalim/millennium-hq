//go:build !unix

package testrunner

import "errors"

// makeFIFO cannot make a named pipe where the OS has none.
func makeFIFO(string) error { return errors.New("no named pipes on this OS") }
