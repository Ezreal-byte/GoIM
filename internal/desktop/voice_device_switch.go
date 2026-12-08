package desktop

import (
	"io"
	"sync"
	"sync/atomic"

	"goim/internal/domain"
	"goim/internal/i18n"
)

type openedCallDevice[T io.Closer] struct {
	id     string
	stream T
}

type callDevice[T io.Closer] struct {
	active    atomic.Pointer[openedCallDevice[T]]
	requested string
	switching atomic.Pointer[callDeviceSwitch]

	mu      sync.Mutex
	changed chan struct{}
}

type callDeviceSwitch struct{ done chan struct{} }

type initialDeviceResult[T io.Closer] struct {
	opened      *openedCallDevice[T]
	requestedID string
	fallback    bool
	err         error
	aborted     bool
}

func (d *callDevice[T]) install(next *openedCallDevice[T], requestedID string) {
	d.requested = requestedID
	d.active.Store(next)
	d.notifyChanged()
}

func (d *callDevice[T]) notifyChanged() {
	d.mu.Lock()
	if d.changed != nil {
		close(d.changed)
		d.changed = nil
	}
	d.mu.Unlock()
}

func (d *callDevice[T]) changeSignal() <-chan struct{} {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.changed == nil {
		d.changed = make(chan struct{})
	}
	return d.changed
}

// A previous driver can disappear while its replacement is opening. Keep the
// media loop alive until the switch settles or the call ends.
func (d *callDevice[T]) waitForReplacement(old *openedCallDevice[T], done <-chan struct{}) bool {
	for pending := d.switching.Load(); pending != nil; pending = d.switching.Load() {
		select {
		case <-pending.done:
		case <-done:
			return false
		}
	}
	return d.active.Load() != old
}

// waitForDevice parks a media loop when no device is currently open, waking as
// soon as a replacement device is installed or the call ends.
func (d *callDevice[T]) waitForDevice(old *openedCallDevice[T], done <-chan struct{}) bool {
	for {
		if d.active.Load() != old {
			return true
		}
		ch := d.changeSignal()
		if d.active.Load() != old {
			return true
		}
		select {
		case <-ch:
		case <-done:
			return false
		}
	}
}

// Start each endpoint independently. If a saved device ID is unavailable, try
// falling back to the system default before degrading to a device-less endpoint
// so calls stay usable without a microphone or speaker.
func openInitialDevice[T io.Closer](runtime *voiceAudioRuntime, callID string, generation uint64, requested *string, open func(string) (T, error)) initialDeviceResult[T] {
	runtime.mu.Lock()
	for !runtime.closed && runtime.generation == generation && runtime.desiredID == callID {
		id := *requested
		runtime.mu.Unlock()
		stream, err := open(id)
		if err == nil {
			return initialDeviceResult[T]{
				opened:      &openedCallDevice[T]{id: id, stream: stream},
				requestedID: id,
			}
		}
		if id != "" {
			runtime.mu.Lock()
			stillSame := !runtime.closed && runtime.generation == generation && runtime.desiredID == callID && *requested == id
			runtime.mu.Unlock()
			if stillSame {
				fallbackStream, fallbackErr := open("")
				if fallbackErr == nil {
					runtime.mu.Lock()
					current := !runtime.closed && runtime.generation == generation && runtime.desiredID == callID
					stillWant := current && *requested == id
					runtime.mu.Unlock()
					if stillWant {
						return initialDeviceResult[T]{
							opened:      &openedCallDevice[T]{id: "", stream: fallbackStream},
							requestedID: id,
							fallback:    true,
						}
					}
					_ = fallbackStream.Close()
					if !current {
						return initialDeviceResult[T]{aborted: true}
					}
					runtime.mu.Lock()
					continue
				}
			}
		}
		runtime.mu.Lock()
		if runtime.closed || runtime.generation != generation || runtime.desiredID != callID {
			runtime.mu.Unlock()
			return initialDeviceResult[T]{aborted: true}
		}
		if id == *requested {
			runtime.mu.Unlock()
			return initialDeviceResult[T]{
				requestedID: id,
				err:         err,
			}
		}
	}
	runtime.mu.Unlock()
	return initialDeviceResult[T]{aborted: true}
}

// Called under runtime.mu. Keep the current endpoint running while the native
// driver opens its replacement. A newer selection or hang-up invalidates it.
func switchCallDevice[T io.Closer](
	runtime *voiceAudioRuntime,
	session *voiceAudioSession,
	device *callDevice[T],
	id string,
	open func(string) (T, error),
	command domain.CommandKind,
	forceRetry bool,
	failurePrefix string,
	onHealth func(missing bool, problem string),
) {
	if !forceRetry && device.requested == id {
		return
	}
	device.requested = id
	old := device.active.Load()
	var pending *callDeviceSwitch
	if old == nil || old.id != id || forceRetry {
		pending = &callDeviceSwitch{done: make(chan struct{})}
	}
	if previous := device.switching.Swap(pending); previous != nil {
		close(previous.done)
	}
	if pending == nil {
		return
	}
	go func() {
		next, err := open(id)
		runtime.mu.Lock()
		if runtime.session != session || device.switching.Load() != pending {
			runtime.mu.Unlock()
			if err == nil {
				_ = next.Close()
			}
			return
		}
		if err == nil {
			device.install(&openedCallDevice[T]{id: id, stream: next}, id)
			session.processor.ResetEcho()
			if onHealth != nil {
				onHealth(false, "")
			}
		}
		device.switching.Store(nil)
		close(pending.done)
		if err == nil {
			invalidate, notify := runtime.invalidate, runtime.onStateChange
			runtime.mu.Unlock()
			if old != nil {
				_ = old.stream.Close()
			}
			if invalidate != nil {
				invalidate()
			}
			if notify != nil {
				notify()
			}
			return
		}
		if old != nil {
			runtime.setNoticeLocked(i18n.T("设备切换失败，继续使用原设备。")+" "+err.Error(), false)
		} else {
			runtime.setNoticeLocked(i18n.T(failurePrefix)+err.Error(), true)
			if onHealth != nil {
				onHealth(true, err.Error())
			}
		}
		submit, invalidate, notify := runtime.submit, runtime.invalidate, runtime.onStateChange
		runtime.mu.Unlock()
		if old != nil && submit != nil {
			submit(domain.Command{Kind: command, CallID: session.callID, Text: old.id, ExpectedDevice: &id})
		}
		if invalidate != nil {
			invalidate()
		}
		if notify != nil {
			notify()
		}
	}()
}
