package target

import (
	"fmt"
	"slices"
	"sync"
)

var (
	mu        sync.RWMutex
	factories = map[string]Factory{}
)

// Register makes a target kind available. It panics on a duplicate kind, which is a programming
// error caught by any test that imports both registrations.
func Register(f Factory) {
	mu.Lock()
	defer mu.Unlock()
	if _, dup := factories[f.Kind()]; dup {
		panic(fmt.Sprintf("target: kind %q registered twice", f.Kind()))
	}
	factories[f.Kind()] = f
}

// Lookup returns the factory for kind.
func Lookup(kind string) (Factory, bool) {
	mu.RLock()
	defer mu.RUnlock()
	f, ok := factories[kind]
	return f, ok
}

// Kinds returns the registered kinds, sorted.
func Kinds() []string {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]string, 0, len(factories))
	for k := range factories {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
