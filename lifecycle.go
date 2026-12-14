package omnifuse

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// Hook holds optional callbacks. Callbacks should respect context cancellation.
type Hook struct {
	OnStart func(context.Context) error
	OnStop  func(context.Context) error
}

// Lifecycle is injected as *Lifecycle during initialization.
type Lifecycle struct {
	mu     sync.Mutex
	hooks  []Hook
	sealed bool
}

// Append registers a hook during Build. Calling Append after Build panics.
func (l *Lifecycle) Append(h Hook) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.sealed {
		panic("omnifuse: lifecycle already sealed")
	}
	l.hooks = append(l.hooks, h)
}

func (l *Lifecycle) seal() {
	l.mu.Lock()
	l.sealed = true
	l.mu.Unlock()
}

// App manages one start/stop cycle. Do not copy an App.
type App struct {
	life                      Lifecycle
	state                     atomic.Uint32
	startTimeout, stopTimeout time.Duration
	bus                       atomic.Pointer[signals]
	log                       EventLogger
}

const (
	fresh uint32 = iota
	starting
	running
	stopping
	stopped
)

// ErrState signals an invalid or overlapping lifecycle transition.
var ErrState = errors.New("omnifuse: invalid lifecycle transition")

// Start runs hooks in order. On failure, completed hooks are stopped in
// reverse order with a separate rollback context.
func (a *App) Start(ctx context.Context) error {
	if !a.state.CompareAndSwap(fresh, starting) {
		return ErrState
	}
	started := 0
	for i, h := range a.life.hooks {
		if ctx.Err() != nil {
			break
		}
		if h.OnStart != nil {
			err := h.OnStart(ctx)
			if a.log != nil {
				a.log.LogEvent(Event{Kind: "start", Target: h.OnStart, Err: err})
			}
			if err != nil {
				return a.rollback(ctx, started, fmt.Errorf("start hook %d: %w", i, err))
			}
		}
		started++
	}
	if err := ctx.Err(); err != nil {
		return a.rollback(ctx, started, err)
	}
	a.state.Store(running)
	return nil
}

func (a *App) rollback(ctx context.Context, n int, cause error) error {
	cleanup, cancel := a.shutdownContext(ctx)
	defer cancel()
	return errors.Join(cause, a.stop(cleanup, n))
}

// Stop runs completed hooks in reverse order, joining errors. Repeated calls
// after shutdown return nil. Overlapping calls return ErrState.
func (a *App) Stop(ctx context.Context) error {
	if !a.state.CompareAndSwap(running, stopping) {
		if a.state.Load() == stopped {
			return nil
		}
		return ErrState
	}
	return a.stop(ctx, len(a.life.hooks))
}

func (a *App) stop(ctx context.Context, n int) error {
	defer a.state.Store(stopped)
	defer a.closeSignals()
	var errs []error
	for i := n - 1; i >= 0; i-- {
		if fn := a.life.hooks[i].OnStop; fn != nil {
			err := fn(ctx)
			if a.log != nil {
				a.log.LogEvent(Event{Kind: "stop", Target: fn, Err: err})
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("stop hook %d: %w", i, err))
			}
		}
	}
	return errors.Join(errs...)
}

// Run starts the app, waits for cancellation, SIGINT, SIGTERM or Shutdown,
// then stops it. It never calls os.Exit. Pass at most one context.
func (a *App) Run(contexts ...context.Context) error {
	ctx := context.Background()
	if len(contexts) > 1 {
		return errors.New("omnifuse: Run accepts at most one context")
	}
	if len(contexts) == 1 {
		ctx = contexts[0]
	}
	startup, cancel := context.WithTimeout(ctx, a.startTimeout)
	err := a.Start(startup)
	cancel()
	if err != nil {
		return err
	}
	select {
	case <-ctx.Done():
	case <-a.Wait():
	}
	cleanup, cancel := a.shutdownContext(ctx)
	defer cancel()
	return a.Stop(cleanup)
}

func (a *App) shutdownContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), a.stopTimeout)
}
