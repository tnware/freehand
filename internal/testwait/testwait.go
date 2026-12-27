// Package testwait holds the time limit tests use while waiting for something
// that must happen.
package testwait

import "time"

// Limit only stops a broken test from hanging; a passing test never waits this
// long. It stays below the 30-second realtime finalization timeout and the
// minute fixture processes live, so a test cannot pass by outlasting either.
const Limit = 20 * time.Second
