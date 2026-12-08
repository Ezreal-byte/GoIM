package desktop

import (
	"fmt"
	"io"
	"sync"
	"sync/atomic"

	"github.com/vivaui/viva/components"

	"goim/internal/domain"
	"goim/internal/i18n"
	voiceaudio "goim/internal/voice"
)

// voiceDevices keeps the native audio backend behind a small seam so call
// orchestration can be exercised without touching a physical microphone.
type voiceDevices struct {
	openCapture  func(string) (voiceaudio.Capture, error)
	openPlayback func(string) (voiceaudio.Playback, error)
}

var systemVoiceDevices = voiceDevices{
	openCapture:  voiceaudio.OpenCapture,
	openPlayback: voiceaudio.OpenPlayback,
}

// voiceAudioHealth describes non-fatal audio device degradation for the active call.
type voiceAudioHealth struct {
	CallID            string
	MicrophoneMissing bool
	SpeakerMissing    bool
	MicrophoneError   string
	SpeakerError      string
}

// voiceAudioRuntime owns the microphone and speaker for the one active direct
// call. It is driven by detached snapshots on OnWake; it never polls the backend
// and never persists media.
type voiceAudioRuntime struct {
	ringtone                incomingRingtone
	mu                      sync.Mutex
	backend                 domain.VoiceAudioBackend
	devices                 voiceDevices
	submit                  func(domain.Command)
	invalidate              func()
	onStateChange           func()
	desiredID               string
	microphoneID, speakerID string
	failedID                string
	generation              uint64
	starting                bool
	session                 *voiceAudioSession
	muted                   bool
	speakerMuted            bool
	microphoneVolume        int
	speakerVolume           int
	processing              voiceaudio.ProcessingOptions
	callHealth              voiceAudioHealth
	pendingNotice           string
	pendingNoticeWarning    bool
	closed                  bool
}

func newVoiceAudioRuntime(backend domain.Backend, submit func(domain.Command), invalidate func()) *voiceAudioRuntime {
	runtime := &voiceAudioRuntime{
		devices: systemVoiceDevices, submit: submit, invalidate: invalidate,
	}
	if audio, ok := backend.(domain.VoiceAudioBackend); ok {
		runtime.backend = audio
	}
	return runtime
}

// sync starts the device streams only after a call becomes active and tears
// them down on every other transition. Opening devices happens on a worker so a
// slow driver cannot stall the UI wake path.
func (runtime *voiceAudioRuntime) sync(call domain.VoiceCall, settings domain.Settings) {
	if runtime == nil {
		return
	}
	settings = call.AudioSettings(settings)
	ringtoneStopped := runtime.ringtone.sync(call, settings, runtime.devices)
	var (
		stop       *voiceAudioSession
		start      bool
		generation uint64
		devices    voiceDevices
	)
	runtime.mu.Lock()
	if runtime.closed {
		runtime.mu.Unlock()
		return
	}
	runtime.muted, runtime.speakerMuted = call.Muted, call.SpeakerMuted
	runtime.microphoneVolume = domain.ClampVoiceVolume(settings.VoiceMicrophoneVolume)
	runtime.speakerVolume = domain.ClampVoiceVolume(settings.VoiceSpeakerVolume)
	runtime.processing = voiceaudio.ProcessingOptions{
		EchoCancellation: !settings.DisableVoiceEchoCancellation,
		NoiseSuppression: !settings.DisableVoiceNoiseSuppression,
	}
	active := call.ID != "" && call.Status == domain.VoiceCallActive
	if !active {
		runtime.failedID = ""
		runtime.callHealth = voiceAudioHealth{}
		if runtime.desiredID != "" || runtime.session != nil || runtime.starting {
			runtime.desiredID = ""
			runtime.generation++
			runtime.starting = false
			stop, runtime.session = runtime.session, nil
		}
		runtime.mu.Unlock()
		if stop != nil {
			stop.stop()
		}
		return
	}
	if runtime.failedID != "" && runtime.failedID != call.ID {
		runtime.failedID = ""
	}
	if runtime.failedID == call.ID {
		if runtime.session != nil {
			runtime.session.setControls(runtime.muted, runtime.speakerMuted, runtime.microphoneVolume, runtime.speakerVolume, runtime.processing)
		}
		runtime.mu.Unlock()
		return
	}
	runtime.microphoneID, runtime.speakerID = settings.VoiceMicrophone, settings.VoiceSpeaker
	if runtime.desiredID != call.ID {
		runtime.desiredID = call.ID
		runtime.callHealth = voiceAudioHealth{CallID: call.ID}
		runtime.generation++
		runtime.starting = false
		stop, runtime.session = runtime.session, nil
	}
	if runtime.session != nil && runtime.desiredID == call.ID {
		runtime.session.setControls(runtime.muted, runtime.speakerMuted, runtime.microphoneVolume, runtime.speakerVolume, runtime.processing)
		runtime.syncDevicesLocked(runtime.session)
		runtime.mu.Unlock()
		if stop != nil {
			stop.stop()
		}
		return
	}
	if !runtime.starting {
		runtime.starting = true
		start = true
		generation = runtime.generation
		devices = runtime.devices
	}
	runtime.mu.Unlock()
	if stop != nil {
		stop.stop()
	}
	if start {
		go func() {
			if ringtoneStopped != nil {
				<-ringtoneStopped
			}
			runtime.mu.Lock()
			current := !runtime.closed && runtime.generation == generation && runtime.desiredID == call.ID
			runtime.mu.Unlock()
			if current {
				runtime.open(call.ID, devices, generation)
			}
		}()
	}
}

func (runtime *voiceAudioRuntime) syncDevicesLocked(session *voiceAudioSession) {
	switchCallDevice(runtime, session, &session.capture, runtime.microphoneID, runtime.devices.openCapture, domain.SetCallMicrophone, false, "无法打开麦克风：", func(missing bool, problem string) {
		if runtime.callHealth.CallID == session.callID {
			runtime.callHealth.MicrophoneMissing = missing
			runtime.callHealth.MicrophoneError = problem
		}
	})
	switchCallDevice(runtime, session, &session.playback, runtime.speakerID, runtime.devices.openPlayback, domain.SetCallSpeaker, false, "无法打开扬声器：", func(missing bool, problem string) {
		if runtime.callHealth.CallID == session.callID {
			runtime.callHealth.SpeakerMissing = missing
			runtime.callHealth.SpeakerError = problem
		}
	})
}

func (runtime *voiceAudioRuntime) setOnStateChange(fn func()) {
	if runtime == nil {
		return
	}
	runtime.mu.Lock()
	runtime.onStateChange = fn
	runtime.mu.Unlock()
}

func (runtime *voiceAudioRuntime) health(callID string) voiceAudioHealth {
	if runtime == nil || callID == "" {
		return voiceAudioHealth{}
	}
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	if runtime.callHealth.CallID != callID {
		return voiceAudioHealth{}
	}
	return runtime.callHealth
}

// retryDevice retries opening the currently selected microphone or speaker
// during a live call (for example after plugging in a headset).
func (runtime *voiceAudioRuntime) retryDevice(callID, kind string) {
	if runtime == nil || callID == "" {
		return
	}
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	if runtime.closed || runtime.session == nil || runtime.session.callID != callID {
		return
	}
	session := runtime.session
	if kind == "扬声器" {
		switchCallDevice(runtime, session, &session.playback, runtime.speakerID, runtime.devices.openPlayback, domain.SetCallSpeaker, true, "无法打开扬声器：", func(missing bool, problem string) {
			if runtime.callHealth.CallID == session.callID {
				runtime.callHealth.SpeakerMissing = missing
				runtime.callHealth.SpeakerError = problem
			}
		})
		return
	}
	switchCallDevice(runtime, session, &session.capture, runtime.microphoneID, runtime.devices.openCapture, domain.SetCallMicrophone, true, "无法打开麦克风：", func(missing bool, problem string) {
		if runtime.callHealth.CallID == session.callID {
			runtime.callHealth.MicrophoneMissing = missing
			runtime.callHealth.MicrophoneError = problem
		}
	})
}

func (runtime *voiceAudioRuntime) setNoticeLocked(message string, warning bool) {
	if message == "" {
		return
	}
	if runtime.pendingNotice == "" || !warning {
		runtime.pendingNotice = message
		runtime.pendingNoticeWarning = warning
	}
}

func (runtime *voiceAudioRuntime) open(callID string, devices voiceDevices, generation uint64) {
	if runtime.backend == nil {
		runtime.fail(callID, generation, nil, i18n.T("当前版本无法建立语音音频通道"))
		return
	}
	captureRes := openInitialDevice(runtime, callID, generation, &runtime.microphoneID, devices.openCapture)
	if captureRes.aborted {
		return
	}
	playbackRes := openInitialDevice(runtime, callID, generation, &runtime.speakerID, devices.openPlayback)
	if playbackRes.aborted {
		if captureRes.opened != nil && captureRes.opened.stream != nil {
			_ = captureRes.opened.stream.Close()
		}
		return
	}
	audio := runtime.backend.VoiceAudio(callID)
	if audio == nil {
		if captureRes.opened != nil && captureRes.opened.stream != nil {
			_ = captureRes.opened.stream.Close()
		}
		if playbackRes.opened != nil && playbackRes.opened.stream != nil {
			_ = playbackRes.opened.stream.Close()
		}
		runtime.fail(callID, generation, nil, i18n.T("语音音频通道不可用"))
		return
	}
	session := &voiceAudioSession{
		callID: callID, audio: audio, done: make(chan struct{}),
		processor: voiceaudio.NewProcessor(voiceaudio.ProcessingOptions{}),
	}
	session.capture.install(captureRes.opened, captureRes.requestedID)
	session.playback.install(playbackRes.opened, playbackRes.requestedID)
	runtime.mu.Lock()
	if runtime.closed || runtime.generation != generation || runtime.desiredID != callID {
		runtime.mu.Unlock()
		session.stop()
		return
	}
	health := voiceAudioHealth{
		CallID:            callID,
		MicrophoneMissing: captureRes.opened == nil,
		SpeakerMissing:    playbackRes.opened == nil,
	}
	if captureRes.err != nil {
		health.MicrophoneError = captureRes.err.Error()
	}
	if playbackRes.err != nil {
		health.SpeakerError = playbackRes.err.Error()
	}
	runtime.callHealth = health
	switch {
	case health.MicrophoneMissing && health.SpeakerMissing:
		runtime.setNoticeLocked(i18n.T("未检测到可用的麦克风和扬声器，已静音进入通话，接入设备后可右键重新选择。"), true)
	case health.MicrophoneMissing:
		runtime.setNoticeLocked(i18n.T("未检测到可用麦克风，已进入仅收听模式。"), true)
	case health.SpeakerMissing:
		runtime.setNoticeLocked(i18n.T("未检测到可用扬声器，已进入仅发言模式。"), true)
	case captureRes.fallback || playbackRes.fallback:
		runtime.setNoticeLocked(i18n.T("原选定的音频设备不可用，已自动切换为系统默认设备。"), true)
	}
	// Device drivers can block while the user changes call controls. Apply the
	// latest values before either stream starts, especially microphone privacy.
	session.setControls(runtime.muted, runtime.speakerMuted, runtime.microphoneVolume, runtime.speakerVolume, runtime.processing)
	runtime.session = session
	runtime.starting = false
	runtime.syncDevicesLocked(session)
	invalidate, notify := runtime.invalidate, runtime.onStateChange
	runtime.mu.Unlock()
	if invalidate != nil {
		invalidate()
	}
	if notify != nil {
		notify()
	}
	session.run(runtime.backend, func(err error) { runtime.fail(callID, generation, session, err.Error()) })
}

func (runtime *voiceAudioRuntime) fail(callID string, generation uint64, session *voiceAudioSession, message string) {
	runtime.mu.Lock()
	runtime.failLocked(callID, generation, session, message)
}

// Consumes runtime.mu and releases it before dispatching the UI and backend callbacks.
func (runtime *voiceAudioRuntime) failLocked(callID string, generation uint64, session *voiceAudioSession, message string) {
	if runtime.closed || runtime.generation != generation || runtime.desiredID != callID || session != nil && runtime.session != session {
		runtime.mu.Unlock()
		return
	}
	runtime.desiredID = ""
	runtime.failedID = callID
	runtime.generation++
	runtime.starting = false
	if runtime.session == session {
		runtime.session = nil
	}
	runtime.setNoticeLocked(message, false)
	submit, invalidate, notify := runtime.submit, runtime.invalidate, runtime.onStateChange
	runtime.mu.Unlock()
	if session != nil {
		session.stop()
	}
	if submit != nil {
		submit(domain.Command{Kind: domain.EndVoiceCall, CallID: callID})
	}
	if invalidate != nil {
		invalidate()
	}
	if notify != nil {
		notify()
	}
}

func (runtime *voiceAudioRuntime) takeNotice() string {
	notice, _ := runtime.takeNoticeMessage()
	return notice
}

func (runtime *voiceAudioRuntime) takeNoticeMessage() (string, components.ToastType) {
	if runtime == nil {
		return "", components.ToastError
	}
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	notice := runtime.pendingNotice
	warning := runtime.pendingNoticeWarning
	runtime.pendingNotice = ""
	runtime.pendingNoticeWarning = false
	if warning {
		return notice, components.ToastWarning
	}
	return notice, components.ToastError
}

func (runtime *voiceAudioRuntime) close() {
	if runtime == nil {
		return
	}
	runtime.ringtone.close()
	runtime.mu.Lock()
	if runtime.closed {
		runtime.mu.Unlock()
		return
	}
	runtime.closed = true
	runtime.desiredID = ""
	runtime.generation++
	runtime.starting = false
	session := runtime.session
	runtime.session = nil
	runtime.mu.Unlock()
	if session != nil {
		session.stop()
	}
}

type voiceAudioSession struct {
	callID           string
	capture          callDevice[voiceaudio.Capture]
	playback         callDevice[voiceaudio.Playback]
	audio            <-chan []byte
	processor        *voiceaudio.Processor
	done             chan struct{}
	stopOnce         sync.Once
	failOnce         sync.Once
	muted            atomic.Bool
	speakerMuted     atomic.Bool
	microphoneVolume atomic.Int32
	speakerVolume    atomic.Int32
}

func (session *voiceAudioSession) run(backend domain.VoiceAudioBackend, failed func(error)) {
	go session.captureLoop(backend, failed)
	go session.playbackLoop(failed)
}

func (session *voiceAudioSession) setControls(muted, speakerMuted bool, microphoneVolume, speakerVolume int, processing voiceaudio.ProcessingOptions) {
	session.muted.Store(muted)
	session.speakerMuted.Store(speakerMuted)
	session.microphoneVolume.Store(int32(microphoneVolume))
	session.speakerVolume.Store(int32(speakerVolume))
	session.processor.SetOptions(processing)
}

func (session *voiceAudioSession) captureLoop(backend domain.VoiceAudioBackend, failed func(error)) {
	pcm := make([]byte, domain.VoiceFrameBytes)
	encoded := make([]byte, domain.VoiceEncodedBytes)
	for {
		if session.stopped() {
			return
		}
		device := session.capture.active.Load()
		if device == nil || device.stream == nil {
			session.processor.DiscardPlaybackReference()
			if !session.capture.waitForDevice(device, session.done) {
				return
			}
			continue
		}
		_, err := io.ReadFull(device.stream, pcm)
		if device != session.capture.active.Load() {
			continue
		}
		if err != nil {
			if session.capture.waitForReplacement(device, session.done) {
				continue
			}
			if !session.stopped() {
				session.fail(failed, fmt.Errorf("%s%w", i18n.T("麦克风读取失败："), err))
			}
			return
		}
		if session.stopped() {
			return
		}
		if session.muted.Load() || session.microphoneVolume.Load() == 0 {
			session.processor.DiscardPlaybackReference()
			continue
		}
		session.processor.ProcessCapture(pcm)
		voiceaudio.ScalePCM16LE(pcm, int(session.microphoneVolume.Load()))
		frame := voiceaudio.EncodePCMUInto(encoded, pcm)
		if err := backend.SendVoiceAudio(session.callID, frame); err != nil {
			if !session.stopped() {
				session.fail(failed, fmt.Errorf("%s%w", i18n.T("语音发送中断："), err))
			}
			return
		}
	}
}

func (session *voiceAudioSession) playbackLoop(failed func(error)) {
	pcm := make([]byte, domain.VoiceMaxEncodedSize*2)
	for {
		select {
		case encoded, ok := <-session.audio:
			if !ok {
				return
			}
			device := session.playback.active.Load()
			if device == nil || device.stream == nil {
				continue
			}
			if session.speakerMuted.Load() || session.speakerVolume.Load() == 0 {
				continue
			}
			decoded := voiceaudio.DecodePCMUInto(pcm, encoded)
			if len(decoded) == 0 {
				continue
			}
			voiceaudio.ScalePCM16LE(decoded, int(session.speakerVolume.Load()))
			session.processor.FeedPlayback(decoded)
			if _, err := device.stream.Write(decoded); err != nil {
				if session.playback.waitForReplacement(device, session.done) {
					continue
				}
				if !session.stopped() {
					session.fail(failed, fmt.Errorf("%s%w", i18n.T("扬声器播放失败："), err))
				}
				return
			}
		case <-session.done:
			return
		}
	}
}

func (session *voiceAudioSession) stopped() bool {
	select {
	case <-session.done:
		return true
	default:
		return false
	}
}

func (session *voiceAudioSession) fail(failed func(error), err error) {
	session.failOnce.Do(func() {
		failed(err)
	})
}

func (session *voiceAudioSession) stop() {
	session.stopOnce.Do(func() {
		close(session.done)
		go func() {
			if c := session.capture.active.Load(); c != nil && c.stream != nil {
				_ = c.stream.Close()
			}
			if p := session.playback.active.Load(); p != nil && p.stream != nil {
				_ = p.stream.Close()
			}
		}()
	})
}
