//go:build legacy_parked

package observer

import (
	"errors"
	"sync"
)

var errStopped = errors.New("observer is stopped")

type generation uint64

type state struct {
	generation   generation
	stopped      bool
	publications []string
}

// control is a process-local publication fence for the isolated observer
// contract. It has no broker, provider, filesystem, or order-runner hooks.
type control struct {
	mu           sync.RWMutex
	generation   generation
	stopped      bool
	publications []string
}

func newControl() *control {
	return &control{generation: 1}
}

func (c *control) beginRead() (generation, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.stopped {
		return 0, errStopped
	}
	return c.generation, nil
}

// stop commits the stopped flag and advances the generation under the same
// lock used by complete. The returned generation acknowledges that commit.
func (c *control) stop() generation {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.stopped {
		c.generation++
		c.stopped = true
	}
	return c.generation
}

// complete publishes only while the read's generation is still active. The
// generation check and append are one critical section, so stop and completion
// have a single observable order.
func (c *control) complete(readGeneration generation, evidence string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stopped || readGeneration != c.generation {
		return false
	}
	c.publications = append(c.publications, evidence)
	return true
}

func (c *control) snapshot() state {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return state{
		generation:   c.generation,
		stopped:      c.stopped,
		publications: append([]string(nil), c.publications...),
	}
}
