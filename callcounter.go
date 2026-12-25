package xlsx

import (
	"errors"
	"math"
	"sync/atomic"
)

const cleaningCalls = math.MinInt32 / 2

var (
	errCallDidNotReturn = errors.New("xlsx: the call did not return")
	errWriterPanicked   = errors.New("xlsx: the writer stopped on a panic")
)

type callCounter struct {
	stopState
	running atomic.Int32
}

func (c *callCounter) countIn() bool {
	return c.running.Add(1) > 0 && !c.stopping.Load()
}

func (c *callCounter) mayStart() bool {
	return c.running.Load() > 0 && !c.stopRequested()
}

func (c *callCounter) countOut() bool {
	return c.running.Add(-1) == 0 && c.claimStopped()
}

func (c *callCounter) claimCleanup() bool {
	return c.running.CompareAndSwap(0, cleaningCalls)
}

func (c *callCounter) claimStopped() bool {
	if !c.stopRequested() || !c.claimCleanup() {
		return false
	}
	if c.stopRequested() {
		return true
	}
	c.endCleanup()
	return false
}

func (c *callCounter) endCleanup() {
	c.running.Add(-cleaningCalls)
}

func (c *callCounter) refusal(closed error) error {
	if c.stopping.Load() {
		return c.stoppedError()
	}
	return closed
}
