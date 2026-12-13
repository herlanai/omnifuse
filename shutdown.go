package omnifuse

import (
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

// Shutdowner requests a graceful shutdown from an injected dependency.
type Shutdowner interface{ Shutdown(...ShutdownOption) error }
type ShutdownSignal struct {
	Signal   os.Signal
	ExitCode int
}
type ShutdownOption func(*ShutdownSignal)

func ExitCode(code int) ShutdownOption { return func(s *ShutdownSignal) { s.ExitCode = code } }

var shutdownKey = keyOf[Shutdowner]()

// Allocate signal handling only for applications that use it.
type signals struct {
	mu       sync.Mutex
	last     *ShutdownSignal
	waits    []chan ShutdownSignal
	done     []chan os.Signal
	incoming chan os.Signal
	cancel   chan struct{}
	closed   bool
}

func (a *App) signals() *signals {
	if s := a.bus.Load(); s != nil {
		return s
	}
	a.bus.CompareAndSwap(nil, new(signals))
	return a.bus.Load()
}

func (s *signals) listen() {
	if s.incoming != nil || s.closed || s.last != nil {
		return
	}
	s.incoming = make(chan os.Signal, 1)
	s.cancel = make(chan struct{})
	signal.Notify(s.incoming, os.Interrupt, syscall.SIGTERM)
	go func() {
		select {
		case sig := <-s.incoming:
			s.broadcast(ShutdownSignal{Signal: sig})
		case <-s.cancel:
		}
	}()
}

func (s *signals) broadcast(v ShutdownSignal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last != nil || s.closed {
		return
	}
	s.last = &v
	for _, w := range s.waits {
		w <- v
	}
	for _, d := range s.done {
		d <- v.Signal
	}
	s.waits, s.done = nil, nil
}

func (a *App) closeSignals() {
	if s := a.bus.Load(); s != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		if !s.closed && s.incoming != nil {
			signal.Stop(s.incoming)
			close(s.cancel)
		}
		s.closed = true
	}
}

// Shutdown broadcasts a shutdown request. Run handles the subsequent Stop.
func (a *App) Shutdown(opts ...ShutdownOption) error {
	v := ShutdownSignal{Signal: syscall.SIGTERM}
	for _, opt := range opts {
		opt(&v)
	}
	a.signals().broadcast(v)
	return nil
}

// Wait returns a new subscription, replaying the first shutdown request.
func (a *App) Wait() <-chan ShutdownSignal {
	s := a.signals()
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := make(chan ShutdownSignal, 1)
	if s.last != nil {
		ch <- *s.last
	} else if a.state.Load() < stopping {
		s.waits = append(s.waits, ch)
		s.listen()
	}
	return ch
}

// Done reports the shutdown signal without the exit code.
func (a *App) Done() <-chan os.Signal {
	s := a.signals()
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := make(chan os.Signal, 1)
	if s.last != nil {
		ch <- s.last.Signal
	} else if a.state.Load() < stopping {
		s.done = append(s.done, ch)
		s.listen()
	}
	return ch
}

const DefaultTimeout = 15 * time.Second

func newApp() *App                         { return &App{startTimeout: DefaultTimeout, stopTimeout: DefaultTimeout} }
func (a *App) StartTimeout() time.Duration { return a.startTimeout }
func (a *App) StopTimeout() time.Duration  { return a.stopTimeout }
