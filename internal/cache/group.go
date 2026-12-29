package cache

import (
	"errors"
	"sync"
)

// Group lets concurrent callers with the same key share one call. The zero
// value is ready to use. The result is shared, so callers must not modify it.
type Group[T any] struct {
	mu    sync.Mutex
	calls map[string]*call[T]
}

type call[T any] struct {
	done  chan struct{}
	value T
	err   error
}

func (g *Group[T]) Do(key string, fn func() (T, error)) (T, error) {
	g.mu.Lock()
	if running, ok := g.calls[key]; ok {
		g.mu.Unlock()
		<-running.done
		return running.value, running.err
	}
	// The error stays if fn panics, so that waiting callers are released.
	c := &call[T]{done: make(chan struct{}), err: errors.New("shared request was aborted")}
	if g.calls == nil {
		g.calls = map[string]*call[T]{}
	}
	g.calls[key] = c
	g.mu.Unlock()

	defer func() {
		g.mu.Lock()
		delete(g.calls, key)
		g.mu.Unlock()
		close(c.done)
	}()
	c.value, c.err = fn()
	return c.value, c.err
}
