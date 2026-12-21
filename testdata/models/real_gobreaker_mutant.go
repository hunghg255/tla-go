// want: invariant CountsAddUp
// tlc: skip (errors are not translated to TLA+)

// Copyright 2015 Sony Corporation. MIT license.
//
// github.com/sony/gobreaker v1.0.0, CircuitBreaker's state machine, with one
// mutation: afterRequest no longer drops a result from an older generation,
// so a slow request's failure lands in the counts of a newer one.
//
// The methods below are the library's, with one mechanical change, because
// tla-go does not run time.Time yet: time.Time is an int64 tick of a
// logical clock (0 is the zero time), so t.IsZero() is t == 0, t.Before(u)
// is t < u and t.Add(d) is t + d. The settings' functions are kept: the
// harness gives ReadyToTrip and OnStateChange, as a user would.
//
// Each Request is one call of Execute: beforeRequest, the request itself
// (a pause: other requests and the clock may run), then afterRequest.
package gobreaker

import (
	"errors"
	"sync"

	"github.com/hunghg255/tla-go/tla"
)

type State int

const (
	StateClosed State = iota
	StateHalfOpen
	StateOpen
)

var (
	ErrTooManyRequests = errors.New("too many requests")
	ErrOpenState       = errors.New("circuit breaker is open")
)

type Counts struct {
	Requests             uint32
	TotalSuccesses       uint32
	TotalFailures        uint32
	ConsecutiveSuccesses uint32
	ConsecutiveFailures  uint32
}

func (c *Counts) onRequest() {
	c.Requests++
}

func (c *Counts) onSuccess() {
	c.TotalSuccesses++
	c.ConsecutiveSuccesses++
	c.ConsecutiveFailures = 0
}

func (c *Counts) onFailure() {
	c.TotalFailures++
	c.ConsecutiveFailures++
	c.ConsecutiveSuccesses = 0
}

func (c *Counts) clear() {
	c.Requests = 0
	c.TotalSuccesses = 0
	c.TotalFailures = 0
	c.ConsecutiveSuccesses = 0
	c.ConsecutiveFailures = 0
}

type CircuitBreaker struct {
	name          string
	maxRequests   uint32
	interval      int64
	timeout       int64
	readyToTrip   func(counts Counts) bool
	isSuccessful  func(err error) bool
	onStateChange func(name string, from State, to State)

	mutex      sync.Mutex
	state      State
	generation uint64
	counts     Counts
	expiry     int64
}

func defaultIsSuccessful(err error) bool {
	return err == nil
}

func (cb *CircuitBreaker) beforeRequest() (uint64, error) {
	cb.mutex.Lock()
	defer cb.mutex.Unlock()

	now := clock
	state, generation := cb.currentState(now)

	if state == StateOpen {
		return generation, ErrOpenState
	} else if state == StateHalfOpen && cb.counts.Requests >= cb.maxRequests {
		return generation, ErrTooManyRequests
	}

	cb.counts.onRequest()
	return generation, nil
}

func (cb *CircuitBreaker) afterRequest(before uint64, success bool) {
	cb.mutex.Lock()
	defer cb.mutex.Unlock()

	now := clock
	state, _ := cb.currentState(now) // mutant: the generation check is gone
	_ = before

	if success {
		cb.onSuccess(state, now)
	} else {
		cb.onFailure(state, now)
	}
}

func (cb *CircuitBreaker) onSuccess(state State, now int64) {
	switch state {
	case StateClosed:
		cb.counts.onSuccess()
	case StateHalfOpen:
		cb.counts.onSuccess()
		if cb.counts.ConsecutiveSuccesses >= cb.maxRequests {
			cb.setState(StateClosed, now)
		}
	}
}

func (cb *CircuitBreaker) onFailure(state State, now int64) {
	switch state {
	case StateClosed:
		cb.counts.onFailure()
		if cb.readyToTrip(cb.counts) {
			cb.setState(StateOpen, now)
		}
	case StateHalfOpen:
		cb.setState(StateOpen, now)
	}
}

func (cb *CircuitBreaker) currentState(now int64) (State, uint64) {
	switch cb.state {
	case StateClosed:
		if !(cb.expiry == 0) && cb.expiry < now {
			cb.toNewGeneration(now)
		}
	case StateOpen:
		if cb.expiry < now {
			cb.setState(StateHalfOpen, now)
		}
	}
	return cb.state, cb.generation
}

func (cb *CircuitBreaker) setState(state State, now int64) {
	if cb.state == state {
		return
	}

	prev := cb.state
	cb.state = state

	cb.toNewGeneration(now)

	if cb.onStateChange != nil {
		cb.onStateChange(cb.name, prev, state)
	}
}

func (cb *CircuitBreaker) toNewGeneration(now int64) {
	cb.generation++
	cb.counts.clear()

	var zero int64
	switch cb.state {
	case StateClosed:
		if cb.interval == 0 {
			cb.expiry = zero
		} else {
			cb.expiry = now + cb.interval
		}
	case StateOpen:
		cb.expiry = now + cb.timeout
	default: // StateHalfOpen
		cb.expiry = zero
	}
}

// ---- the harness ----

// MaxRequests 2, Interval 2, Timeout 1; the clock starts at 1 so that
// expiry 0 means "no expiry", as the zero time.Time does.
var cb = CircuitBreaker{
	name:         "cb",
	maxRequests:  2,
	interval:     2,
	timeout:      1,
	readyToTrip:  func(counts Counts) bool { return counts.ConsecutiveFailures > 1 },
	isSuccessful: defaultIsSuccessful,
	onStateChange: func(name string, from State, to State) {
		lastFrom, lastTo = from, to
	},
	generation: 1,
	expiry:     3,
}

// The last change OnStateChange was told of.
var lastFrom, lastTo State

var errFailed = errors.New("the request failed")

var clock int64 = 1

// The requests let through in the current generation while half-open,
// and those let through while the breaker was open.
var admittedHalfOpen, admittedOpen int

//tla:max_calls 4
func Request(success bool) {
	stateBefore := cb.state
	generation, err := cb.beforeRequest()
	if err != nil {
		return
	}
	if cb.state == StateHalfOpen {
		admittedHalfOpen++
	}
	if stateBefore == StateOpen && cb.state == StateOpen {
		admittedOpen++
	}
	tla.Yield() // the request runs
	if cb.generation == generation && cb.state == StateHalfOpen {
		admittedHalfOpen--
	}
	var reqErr error
	if !success {
		reqErr = errFailed
	}
	cb.afterRequest(generation, cb.isSuccessful(reqErr))
	if cb.state != StateHalfOpen {
		admittedHalfOpen = 0
	}
}

// Time passes.
func Tick() {
	if clock < 4 {
		clock++
	}
}

// "the CircuitBreaker allows a limited number of requests to pass through"
// in half-open: never more than MaxRequests at once.
func HalfOpenLimited() bool {
	return cb.state != StateHalfOpen || cb.counts.Requests <= cb.maxRequests
}

// No request passes while the breaker is open.
func NothingPassesWhenOpen() bool {
	return admittedOpen == 0
}

// Counts of one generation add up: every success or failure is of a request
// let through in that generation.
func CountsAddUp() bool {
	c := cb.counts
	return c.TotalSuccesses+c.TotalFailures <= c.Requests &&
		(c.ConsecutiveSuccesses == 0 || c.ConsecutiveFailures == 0) &&
		c.ConsecutiveSuccesses <= c.TotalSuccesses && c.ConsecutiveFailures <= c.TotalFailures
}

// An open breaker always has an expiry; a half-open one never does.
func ExpiryMatchesState() bool {
	return (cb.state != StateOpen || cb.expiry != 0) && (cb.state != StateHalfOpen || cb.expiry == 0)
}

// The mutex is never held between calls.
func Unlocked() bool {
	if cb.mutex.TryLock() {
		cb.mutex.Unlock()
		return true
	}
	return false
}

// OnStateChange hears only of the changes the state machine allows.
func ValidChanges() bool {
	switch {
	case lastFrom == lastTo:
		return lastFrom == StateClosed // nothing changed yet
	case lastFrom == StateClosed:
		return lastTo == StateOpen
	case lastFrom == StateOpen:
		return lastTo == StateHalfOpen
	}
	return lastTo == StateClosed || lastTo == StateOpen
}
