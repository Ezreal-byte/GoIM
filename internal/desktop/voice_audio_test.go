package desktop

import (
	"bytes"
	"errors"
	"io"
	"math"
	"math/rand"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vivaui/viva/components"

	"goim/internal/domain"
	"goim/internal/i18n"
	voiceaudio "goim/internal/voice"
)

type fakeVoiceAudioBackend struct {
	mu       sync.Mutex
	commands []domain.Command
	updates  chan struct{}
	audio    chan []byte
	sent     chan []byte
}

func newFakeVoiceAudioBackend() *fakeVoiceAudioBackend {
	return &fakeVoiceAudioBackend{
		updates: make(chan struct{}, 8),
		audio:   make(chan []byte, 8),
		sent:    make(chan []byte, 8),
	}
}

func (backend *fakeVoiceAudioBackend) Snapshot() domain.State { return domain.State{} }

func (backend *fakeVoiceAudioBackend) Submit(command domain.Command) {
	backend.mu.Lock()
	backend.commands = append(backend.commands, command)
	backend.mu.Unlock()
}

func (backend *fakeVoiceAudioBackend) Updates() <-chan struct{} { return backend.updates }

func (backend *fakeVoiceAudioBackend) VoiceAudio(string) <-chan []byte { return backend.audio }

func (backend *fakeVoiceAudioBackend) SendVoiceAudio(_ string, encoded []byte) error {
	backend.sent <- append([]byte(nil), encoded...)
	return nil
}

type fakeVoiceCapture struct {
	frames  chan []byte
	done    chan struct{}
	closed  chan struct{}
	closeMu sync.Once
}

func newFakeVoiceCapture() *fakeVoiceCapture {
	return &fakeVoiceCapture{
		frames: make(chan []byte, 4), done: make(chan struct{}), closed: make(chan struct{}),
	}
}

func (capture *fakeVoiceCapture) Read(pcm []byte) (int, error) {
	select {
	case frame := <-capture.frames:
		return copy(pcm, frame), nil
	case <-capture.done:
		return 0, io.EOF
	}
}

func (capture *fakeVoiceCapture) Close() error {
	capture.closeMu.Do(func() {
		close(capture.done)
		close(capture.closed)
	})
	return nil
}

type fakeVoicePlayback struct {
	writes  chan []byte
	done    chan struct{}
	closed  chan struct{}
	closeMu sync.Once
}

func newFakeVoicePlayback() *fakeVoicePlayback {
	return &fakeVoicePlayback{
		writes: make(chan []byte, 8), done: make(chan struct{}), closed: make(chan struct{}),
	}
}

func (playback *fakeVoicePlayback) Write(pcm []byte) (int, error) {
	frame := append([]byte(nil), pcm...)
	select {
	case playback.writes <- frame:
		return len(pcm), nil
	case <-playback.done:
		return 0, io.EOF
	}
}

func (playback *fakeVoicePlayback) Close() error {
	playback.closeMu.Do(func() {
		close(playback.done)
		close(playback.closed)
	})
	return nil
}

func receiveVoiceBytes(t *testing.T, stream <-chan []byte, description string) []byte {
	t.Helper()
	select {
	case frame := <-stream:
		return frame
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for %s", description)
		return nil
	}
}

func requireNoVoiceBytes(t *testing.T, stream <-chan []byte, description string) {
	t.Helper()
	select {
	case frame := <-stream:
		t.Fatalf("%s unexpectedly delivered %x", description, frame)
	case <-time.After(80 * time.Millisecond):
	}
}

func TestVoiceAudioRuntimeCarriesCapturePlaybackAndMutes(t *testing.T) {
	backend := newFakeVoiceAudioBackend()
	capture := newFakeVoiceCapture()
	playback := newFakeVoicePlayback()
	openedCapture := make(chan string, 1)
	openedPlayback := make(chan string, 1)
	runtime := newVoiceAudioRuntime(backend, backend.Submit, func() {})
	t.Cleanup(runtime.close)
	runtime.devices = voiceDevices{
		openCapture: func(id string) (voiceaudio.Capture, error) {
			openedCapture <- id
			return capture, nil
		},
		openPlayback: func(id string) (voiceaudio.Playback, error) {
			openedPlayback <- id
			return playback, nil
		},
	}
	settings := domain.Settings{
		VoiceMicrophone: "mic:studio", VoiceSpeaker: "speaker:room",
		VoiceMicrophoneVolume: 50, VoiceSpeakerVolume: 25,
		DisableVoiceEchoCancellation: true, DisableVoiceNoiseSuppression: true,
	}
	call := domain.VoiceCall{ID: "call-audio", PeerID: "peer", Status: domain.VoiceCallActive}
	runtime.sync(call, settings)
	if id := <-openedCapture; id != "mic:studio" {
		t.Fatalf("capture device = %q", id)
	}
	if id := <-openedPlayback; id != "speaker:room" {
		t.Fatalf("playback device = %q", id)
	}

	pcm := make([]byte, domain.VoiceFrameBytes)
	for index := 0; index < len(pcm); index += 2 {
		sample := int16((index*7919)%30000 - 15000)
		pcm[index], pcm[index+1] = byte(uint16(sample)), byte(uint16(sample)>>8)
	}
	capture.frames <- pcm
	encoded := receiveVoiceBytes(t, backend.sent, "encoded microphone frame")
	scaledPCM := append([]byte(nil), pcm...)
	voiceaudio.ScalePCM16LE(scaledPCM, 50)
	if want := voiceaudio.EncodePCMU(scaledPCM); !bytes.Equal(encoded, want) {
		t.Fatalf("encoded microphone frame differs: got %x want %x", encoded, want)
	}

	remote := []byte{0x00, 0x40, 0x80, 0xc0, 0xff}
	backend.audio <- remote
	played := receiveVoiceBytes(t, playback.writes, "decoded remote frame")
	wantPlayed := voiceaudio.DecodePCMU(remote)
	voiceaudio.ScalePCM16LE(wantPlayed, 25)
	if !bytes.Equal(played, wantPlayed) {
		t.Fatalf("decoded remote frame differs: got %x want %x", played, wantPlayed)
	}

	settings.VoiceMicrophoneVolume, settings.VoiceSpeakerVolume = 20, 75
	runtime.sync(call, settings)
	capture.frames <- pcm
	encoded = receiveVoiceBytes(t, backend.sent, "adjusted microphone frame")
	scaledPCM = append(scaledPCM[:0], pcm...)
	voiceaudio.ScalePCM16LE(scaledPCM, 20)
	if want := voiceaudio.EncodePCMU(scaledPCM); !bytes.Equal(encoded, want) {
		t.Fatalf("adjusted microphone frame differs: got %x want %x", encoded, want)
	}
	backend.audio <- remote
	played = receiveVoiceBytes(t, playback.writes, "adjusted playback frame")
	wantPlayed = voiceaudio.DecodePCMU(remote)
	voiceaudio.ScalePCM16LE(wantPlayed, 75)
	if !bytes.Equal(played, wantPlayed) {
		t.Fatalf("adjusted playback frame differs: got %x want %x", played, wantPlayed)
	}

	call.Muted = true
	runtime.sync(call, settings)
	capture.frames <- pcm
	requireNoVoiceBytes(t, backend.sent, "muted microphone")

	call.Muted, call.SpeakerMuted = false, true
	runtime.sync(call, settings)
	backend.audio <- remote
	requireNoVoiceBytes(t, playback.writes, "muted speaker")

	call.SpeakerMuted = false
	runtime.sync(call, settings)
	capture.frames <- pcm
	_ = receiveVoiceBytes(t, backend.sent, "microphone after unmute")
	backend.audio <- remote
	_ = receiveVoiceBytes(t, playback.writes, "speaker after unmute")

	settings.VoiceMicrophoneVolume, settings.VoiceSpeakerVolume = 0, 0
	runtime.sync(call, settings)
	capture.frames <- pcm
	requireNoVoiceBytes(t, backend.sent, "zero-volume microphone")
	backend.audio <- remote
	requireNoVoiceBytes(t, playback.writes, "zero-volume speaker")

	runtime.sync(domain.VoiceCall{}, settings)
	select {
	case <-capture.closed:
	case <-time.After(2 * time.Second):
		t.Fatal("microphone was not closed after the call")
	}
	select {
	case <-playback.closed:
	case <-time.After(2 * time.Second):
		t.Fatal("speaker was not closed after the call")
	}
}

func TestVoiceAudioSwitchKeepsCallAndRejectsObsoleteDevice(t *testing.T) {
	backend := newFakeVoiceAudioBackend()
	commands := make(chan domain.Command, 4)
	runtime := newVoiceAudioRuntime(backend, func(c domain.Command) { commands <- c }, nil)
	t.Cleanup(runtime.close)
	mic, nextMic, obsolete := newFakeVoiceCapture(), newFakeVoiceCapture(), newFakeVoiceCapture()
	speaker, nextSpeaker := newFakeVoicePlayback(), newFakeVoicePlayback()
	opening, release := make(chan struct{}), make(chan struct{})
	runtime.devices = voiceDevices{
		openCapture: func(id string) (voiceaudio.Capture, error) {
			switch id {
			case "slow":
				close(opening)
				<-release
				return obsolete, nil
			case "usb":
				return nextMic, nil
			default:
				return mic, nil
			}
		},
		openPlayback: func(id string) (voiceaudio.Playback, error) {
			switch id {
			case "missing":
				return nil, errors.New("unplugged")
			case "headphones":
				return nextSpeaker, nil
			default:
				return speaker, nil
			}
		},
	}
	settings := domain.DefaultSettings("")
	call := domain.VoiceCall{ID: "live", Status: domain.VoiceCallActive}
	runtime.sync(call, settings)
	session := waitVoiceSession(t, runtime)
	call.Audio = domain.CallAudioOptions{HasMicrophone: true, Microphone: "slow", HasSpeaker: true, Speaker: "missing"}
	runtime.sync(call, settings)
	select {
	case <-opening:
	case <-time.After(2 * time.Second):
		t.Fatal("slow microphone did not start opening")
	}
	select {
	case cmd := <-commands:
		if cmd.Kind != domain.SetCallSpeaker || cmd.CallID != call.ID || cmd.ExpectedDevice == nil || *cmd.ExpectedDevice != "missing" || cmd.Text != "" {
			t.Fatalf("wrong device failure recovery: %+v", cmd)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("device failure was not reported")
	}
	backend.audio <- []byte{40}
	receiveVoiceBytes(t, speaker.writes, "retained speaker")
	mic.frames <- make([]byte, domain.VoiceFrameBytes)
	receiveVoiceBytes(t, backend.sent, "retained microphone")
	call.Audio.Microphone, call.Audio.Speaker = "usb", "headphones"
	runtime.sync(call, settings)
	close(release)
	for _, ch := range []chan struct{}{obsolete.closed, mic.closed, speaker.closed} {
		select {
		case <-ch:
		case <-time.After(2 * time.Second):
			t.Fatal("obsolete device remained open")
		}
	}
	nextMic.frames <- make([]byte, domain.VoiceFrameBytes)
	receiveVoiceBytes(t, backend.sent, "switched microphone")
	backend.audio <- []byte{40}
	receiveVoiceBytes(t, nextSpeaker.writes, "switched speaker")
	if session != waitVoiceSession(t, runtime) || session.stopped() {
		t.Fatal("switch replaced the call")
	}
}

type plainVoiceBackend struct {
	mu       sync.Mutex
	commands []domain.Command
	updates  chan struct{}
}

func newPlainVoiceBackend() *plainVoiceBackend {
	return &plainVoiceBackend{updates: make(chan struct{}, 4)}
}

func (*plainVoiceBackend) Snapshot() domain.State { return domain.State{} }

func (backend *plainVoiceBackend) Submit(command domain.Command) {
	backend.mu.Lock()
	backend.commands = append(backend.commands, command)
	backend.mu.Unlock()
}

func (backend *plainVoiceBackend) Updates() <-chan struct{} { return backend.updates }

func (backend *plainVoiceBackend) commandCount() int {
	backend.mu.Lock()
	defer backend.mu.Unlock()
	return len(backend.commands)
}

func TestVoiceAudioRuntimeEndsUnsupportedCallOnce(t *testing.T) {
	backend := newPlainVoiceBackend()
	runtime := newVoiceAudioRuntime(backend, backend.Submit, func() {})
	t.Cleanup(runtime.close)
	call := domain.VoiceCall{ID: "call-unsupported", Status: domain.VoiceCallActive}
	runtime.sync(call, domain.Settings{})
	deadline := time.Now().Add(2 * time.Second)
	for backend.commandCount() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if backend.commandCount() != 1 {
		t.Fatalf("unsupported audio commands = %d, want 1", backend.commandCount())
	}
	backend.mu.Lock()
	command := backend.commands[0]
	backend.mu.Unlock()
	if command.Kind != domain.EndVoiceCall || command.CallID != call.ID {
		t.Fatalf("unsupported audio command = %+v", command)
	}
	if notice := runtime.takeNotice(); notice == "" {
		t.Fatal("unsupported audio did not report a notice")
	}
	runtime.sync(call, domain.Settings{})
	time.Sleep(20 * time.Millisecond)
	if backend.commandCount() != 1 {
		t.Fatalf("unsupported audio was retried: %d commands", backend.commandCount())
	}
}

type failingVoiceCapture struct{}

func (failingVoiceCapture) Read([]byte) (int, error) { return 0, errors.New("read failed") }
func (failingVoiceCapture) Close() error             { return nil }

type idleVoicePlayback struct{}

func (idleVoicePlayback) Write(pcm []byte) (int, error) { return len(pcm), nil }
func (idleVoicePlayback) Close() error                  { return nil }

func TestVoiceAudioRuntimeReportsDeviceFailure(t *testing.T) {
	backend := newFakeVoiceAudioBackend()
	runtime := newVoiceAudioRuntime(backend, backend.Submit, func() {})
	t.Cleanup(runtime.close)
	runtime.devices = voiceDevices{
		openCapture: func(string) (voiceaudio.Capture, error) {
			return failingVoiceCapture{}, nil
		},
		openPlayback: func(string) (voiceaudio.Playback, error) {
			return idleVoicePlayback{}, nil
		},
	}
	call := domain.VoiceCall{ID: "call-failure", Status: domain.VoiceCallActive}
	runtime.sync(call, domain.Settings{})
	deadline := time.Now().Add(2 * time.Second)
	for {
		backend.mu.Lock()
		count := len(backend.commands)
		backend.mu.Unlock()
		if count > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("device failure did not end the call")
		}
		time.Sleep(time.Millisecond)
	}
	if notice := runtime.takeNotice(); !bytes.Contains([]byte(notice), []byte(i18n.T("麦克风读取失败："))) {
		t.Fatalf("device failure notice = %q", notice)
	}
	backend.mu.Lock()
	command := backend.commands[0]
	backend.mu.Unlock()
	if command.Kind != domain.EndVoiceCall || command.CallID != call.ID {
		t.Fatalf("device failure command = %+v", command)
	}
}

func waitVoiceSession(t *testing.T, runtime *voiceAudioRuntime) *voiceAudioSession {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		runtime.mu.Lock()
		session := runtime.session
		runtime.mu.Unlock()
		if session != nil {
			return session
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("audio devices did not finish opening")
	return nil
}

func TestVoiceAudioOpeningUsesLatestControls(t *testing.T) {
	backend := newFakeVoiceAudioBackend()
	runtime := newVoiceAudioRuntime(backend, backend.Submit, nil)
	t.Cleanup(runtime.close)
	opening, release := make(chan struct{}), make(chan struct{})
	runtime.devices = voiceDevices{
		openCapture: func(string) (voiceaudio.Capture, error) {
			close(opening)
			<-release
			return newFakeVoiceCapture(), nil
		},
		openPlayback: func(string) (voiceaudio.Playback, error) { return newFakeVoicePlayback(), nil },
	}
	call := domain.VoiceCall{ID: "opening", Status: domain.VoiceCallActive}
	settings := domain.Settings{VoiceMicrophoneVolume: 100, VoiceSpeakerVolume: 100}
	runtime.sync(call, settings)
	<-opening
	call.Muted, call.SpeakerMuted = true, true
	settings.VoiceMicrophoneVolume, settings.VoiceSpeakerVolume = 25, 50
	runtime.sync(call, settings)
	close(release)
	session := waitVoiceSession(t, runtime)
	if !session.muted.Load() || !session.speakerMuted.Load() || session.microphoneVolume.Load() != 25 || session.speakerVolume.Load() != 50 {
		t.Fatal("device opening discarded the latest mute or volume settings")
	}
}

func TestVoiceAudioIgnoresObsoleteOpeningFailure(t *testing.T) {
	backend := newFakeVoiceAudioBackend()
	runtime := newVoiceAudioRuntime(backend, backend.Submit, nil)
	t.Cleanup(runtime.close)
	opening, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	oldDevices := voiceDevices{
		openCapture: func(string) (voiceaudio.Capture, error) {
			close(opening)
			<-release
			return nil, errors.New("obsolete microphone failure")
		},
	}
	call := domain.VoiceCall{ID: "same-call", Status: domain.VoiceCallActive}
	runtime.mu.Lock()
	runtime.desiredID, runtime.generation, runtime.starting = call.ID, 1, true
	runtime.mu.Unlock()
	go func() {
		runtime.open(call.ID, oldDevices, 1)
		close(finished)
	}()
	<-opening
	runtime.sync(domain.VoiceCall{}, domain.Settings{})
	runtime.devices = voiceDevices{
		openCapture:  func(string) (voiceaudio.Capture, error) { return newFakeVoiceCapture(), nil },
		openPlayback: func(string) (voiceaudio.Playback, error) { return newFakeVoicePlayback(), nil },
	}
	runtime.sync(call, domain.Settings{})
	session := waitVoiceSession(t, runtime)
	close(release)
	<-finished
	backend.mu.Lock()
	count := len(backend.commands)
	backend.mu.Unlock()
	if count != 0 || runtime.takeNotice() != "" || session.stopped() {
		t.Fatal("obsolete device opening failure ended the current session")
	}
}

func TestVoiceAudioRuntimeCancelsEchoAndAppliesLiveToggle(t *testing.T) {
	backend := newFakeVoiceAudioBackend()
	capture := newFakeVoiceCapture()
	playback := newFakeVoicePlayback()
	runtime := newVoiceAudioRuntime(backend, backend.Submit, func() {})
	t.Cleanup(runtime.close)
	runtime.devices = voiceDevices{
		openCapture:  func(string) (voiceaudio.Capture, error) { return capture, nil },
		openPlayback: func(string) (voiceaudio.Playback, error) { return playback, nil },
	}
	settings := domain.DefaultSettings("")
	call := domain.VoiceCall{ID: "call-dsp", PeerID: "peer", Status: domain.VoiceCallActive}
	runtime.sync(call, settings)
	session := waitVoiceSession(t, runtime)
	if opts := session.processor.Options(); !opts.EchoCancellation || !opts.NoiseSuppression {
		t.Fatalf("default call processing options = %+v, want both enabled", opts)
	}

	// Simulate 120 frames (2.4 s) of far-end playback returning to the microphone
	// 2 frames (40 ms) later at 55% amplitude.
	rng := rand.New(rand.NewSource(99))
	const totalFrames = 120
	const delayFrames = 2
	history := make([][]byte, 0, totalFrames)
	var micPower, sentPower float64

	for f := range totalFrames {
		farPCM := make([]byte, domain.VoiceFrameBytes)
		for i := range domain.VoiceFrameSamples {
			ts := float64(f*domain.VoiceFrameSamples+i) / float64(domain.VoiceSampleRate)
			val := (0.28*math.Sin(2*math.Pi*220*ts) + 0.16*math.Sin(2*math.Pi*520*ts) + rng.NormFloat64()*0.12)
			s := int16(max(-32768, min(32767, int(math.Round(val*32767)))))
			farPCM[i*2], farPCM[i*2+1] = byte(uint16(s)), byte(uint16(s)>>8)
		}
		encodedFar := voiceaudio.EncodePCMU(farPCM)
		backend.audio <- encodedFar
		played := receiveVoiceBytes(t, playback.writes, "played far-end frame")
		history = append(history, played)

		micPCM := make([]byte, domain.VoiceFrameBytes)
		if f >= delayFrames {
			src := history[f-delayFrames]
			for i := 0; i+1 < len(micPCM); i += 2 {
				s := int16(uint16(src[i]) | uint16(src[i+1])<<8)
				echoSample := int16(int32(s) * 55 / 100)
				micPCM[i], micPCM[i+1] = byte(uint16(echoSample)), byte(uint16(echoSample)>>8)
			}
		}
		capture.frames <- micPCM
		sentEncoded := receiveVoiceBytes(t, backend.sent, "processed capture frame")
		if f >= 70 {
			sentDecoded := voiceaudio.DecodePCMU(sentEncoded)
			for i := 0; i+1 < len(micPCM); i += 2 {
				ms := float64(int16(uint16(micPCM[i])|uint16(micPCM[i+1])<<8)) / 32768.0
				ss := float64(int16(uint16(sentDecoded[i])|uint16(sentDecoded[i+1])<<8)) / 32768.0
				micPower += ms * ms
				sentPower += ss * ss
			}
		}
	}
	erleDB := 10 * math.Log10(micPower/(sentPower+1e-12))
	t.Logf("live voiceAudioRuntime AEC+NS echo attenuation = %.2f dB", erleDB)
	if erleDB < 14.0 {
		t.Fatalf("live runtime echo attenuation = %.2f dB, want >= 14.0 dB", erleDB)
	}

	// Disabling both options mid-call takes effect immediately and returns to pass-through.
	settings.DisableVoiceEchoCancellation = true
	settings.DisableVoiceNoiseSuppression = true
	runtime.sync(call, settings)
	raw := make([]byte, domain.VoiceFrameBytes)
	for i := range domain.VoiceFrameSamples {
		s := int16((i*3571)%24000 - 12000)
		raw[i*2], raw[i*2+1] = byte(uint16(s)), byte(uint16(s)>>8)
	}
	capture.frames <- raw
	sent := receiveVoiceBytes(t, backend.sent, "pass-through frame after disabling DSP")
	if want := voiceaudio.EncodePCMU(raw); !bytes.Equal(sent, want) {
		t.Fatal("disabling AEC/NS mid-call did not immediately restore raw pass-through")
	}
}

func TestVoiceAudioFallsBackToDefaultWhenSelectedDeviceUnavailable(t *testing.T) {
	backend := newFakeVoiceAudioBackend()
	mic := newFakeVoiceCapture()
	speaker := newFakeVoicePlayback()
	runtime := newVoiceAudioRuntime(backend, backend.Submit, func() {})
	t.Cleanup(runtime.close)

	var micAttempts, speakerAttempts []string
	var mu sync.Mutex
	runtime.devices = voiceDevices{
		openCapture: func(id string) (voiceaudio.Capture, error) {
			mu.Lock()
			micAttempts = append(micAttempts, id)
			mu.Unlock()
			if id != "" {
				return nil, errors.New("device ID out of range")
			}
			return mic, nil
		},
		openPlayback: func(id string) (voiceaudio.Playback, error) {
			mu.Lock()
			speakerAttempts = append(speakerAttempts, id)
			mu.Unlock()
			if id != "" {
				return nil, errors.New("device ID out of range")
			}
			return speaker, nil
		},
	}

	settings := domain.Settings{
		VoiceMicrophone: "mic:removed", VoiceSpeaker: "speaker:removed",
		VoiceMicrophoneVolume: 100, VoiceSpeakerVolume: 100,
		DisableVoiceEchoCancellation: true, DisableVoiceNoiseSuppression: true,
	}
	call := domain.VoiceCall{ID: "call-fallback", PeerID: "peer", Status: domain.VoiceCallActive}
	runtime.sync(call, settings)
	session := waitVoiceSession(t, runtime)
	if session.stopped() {
		t.Fatal("call ended instead of falling back to system default devices")
	}
	notice, tone := runtime.takeNoticeMessage()
	if tone != components.ToastWarning || notice == "" {
		t.Fatalf("fallback notice = (%q, %v), want non-empty warning", notice, tone)
	}
	if h := runtime.health(call.ID); h.MicrophoneMissing || h.SpeakerMissing {
		t.Fatalf("expected healthy fallback devices, got %+v", h)
	}

	// Subsequent sync with the same saved settings must not repeatedly reopen the missing IDs.
	runtime.sync(call, settings)
	time.Sleep(30 * time.Millisecond)
	mu.Lock()
	gotMic, gotSpeaker := append([]string(nil), micAttempts...), append([]string(nil), speakerAttempts...)
	mu.Unlock()
	if len(gotMic) != 2 || gotMic[0] != "mic:removed" || gotMic[1] != "" {
		t.Fatalf("microphone open attempts = %v, want [mic:removed \"\"]", gotMic)
	}
	if len(gotSpeaker) != 2 || gotSpeaker[0] != "speaker:removed" || gotSpeaker[1] != "" {
		t.Fatalf("speaker open attempts = %v, want [speaker:removed \"\"]", gotSpeaker)
	}

	mic.frames <- make([]byte, domain.VoiceFrameBytes)
	receiveVoiceBytes(t, backend.sent, "fallback microphone frame")
	backend.audio <- []byte{0x42}
	receiveVoiceBytes(t, speaker.writes, "fallback speaker frame")
	backend.mu.Lock()
	cmdCount := len(backend.commands)
	backend.mu.Unlock()
	if cmdCount != 0 {
		t.Fatalf("fallback call sent unexpected commands: %d", cmdCount)
	}
}

func TestVoiceAudioListenOnlyWithoutMicrophoneAndRecoversOnSwitch(t *testing.T) {
	backend := newFakeVoiceAudioBackend()
	speaker := newFakeVoicePlayback()
	usbMic := newFakeVoiceCapture()
	runtime := newVoiceAudioRuntime(backend, backend.Submit, func() {})
	t.Cleanup(runtime.close)

	runtime.devices = voiceDevices{
		openCapture: func(id string) (voiceaudio.Capture, error) {
			if id == "mic:usb" {
				return usbMic, nil
			}
			return nil, errors.New("no microphone installed")
		},
		openPlayback: func(string) (voiceaudio.Playback, error) { return speaker, nil },
	}

	settings := domain.DefaultSettings("")
	call := domain.VoiceCall{ID: "call-listen-only", PeerID: "peer", Status: domain.VoiceCallActive}
	runtime.sync(call, settings)
	session := waitVoiceSession(t, runtime)
	if session.stopped() {
		t.Fatal("missing microphone unexpectedly ended the call")
	}
	h := runtime.health(call.ID)
	if !h.MicrophoneMissing || h.SpeakerMissing {
		t.Fatalf("unexpected health without microphone: %+v", h)
	}
	notice, tone := runtime.takeNoticeMessage()
	if tone != components.ToastWarning || !bytes.Contains([]byte(notice), []byte(i18n.T("仅收听"))) {
		t.Fatalf("unexpected listen-only notice: (%q, %v)", notice, tone)
	}

	// Remote audio still plays cleanly without a microphone.
	backend.audio <- []byte{0x55}
	receiveVoiceBytes(t, speaker.writes, "remote audio in listen-only mode")

	// Plugging in and switching to a microphone resumes capture live.
	call.Audio = domain.CallAudioOptions{HasMicrophone: true, Microphone: "mic:usb"}
	runtime.sync(call, settings)
	deadline := time.Now().Add(2 * time.Second)
	for runtime.health(call.ID).MicrophoneMissing && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if runtime.health(call.ID).MicrophoneMissing {
		t.Fatal("microphone missing flag did not clear after switching to USB mic")
	}
	usbMic.frames <- make([]byte, domain.VoiceFrameBytes)
	receiveVoiceBytes(t, backend.sent, "recovered microphone frame")
	backend.mu.Lock()
	cmdCount := len(backend.commands)
	backend.mu.Unlock()
	if cmdCount != 0 {
		t.Fatalf("listen-only call sent unexpected commands: %d", cmdCount)
	}
}

func TestVoiceAudioSpeakOnlyWithoutSpeakerAndRecoversOnSwitch(t *testing.T) {
	backend := newFakeVoiceAudioBackend()
	mic := newFakeVoiceCapture()
	headset := newFakeVoicePlayback()
	runtime := newVoiceAudioRuntime(backend, backend.Submit, func() {})
	t.Cleanup(runtime.close)

	runtime.devices = voiceDevices{
		openCapture: func(string) (voiceaudio.Capture, error) { return mic, nil },
		openPlayback: func(id string) (voiceaudio.Playback, error) {
			if id == "speaker:headset" {
				return headset, nil
			}
			return nil, errors.New("no speaker installed")
		},
	}

	settings := domain.DefaultSettings("")
	call := domain.VoiceCall{ID: "call-speak-only", PeerID: "peer", Status: domain.VoiceCallActive}
	runtime.sync(call, settings)
	session := waitVoiceSession(t, runtime)
	if session.stopped() {
		t.Fatal("missing speaker unexpectedly ended the call")
	}
	if h := runtime.health(call.ID); h.MicrophoneMissing || !h.SpeakerMissing {
		t.Fatalf("unexpected health without speaker: %+v", h)
	}

	// Local capture works and incoming frames are drained without blocking.
	mic.frames <- make([]byte, domain.VoiceFrameBytes)
	receiveVoiceBytes(t, backend.sent, "local mic in speak-only mode")
	for range 16 {
		select {
		case backend.audio <- []byte{0x22}:
		case <-time.After(time.Second):
			t.Fatal("remote audio channel blocked when speaker was missing")
		}
	}

	call.Audio = domain.CallAudioOptions{HasSpeaker: true, Speaker: "speaker:headset"}
	runtime.sync(call, settings)
	deadline := time.Now().Add(2 * time.Second)
	for runtime.health(call.ID).SpeakerMissing && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if runtime.health(call.ID).SpeakerMissing {
		t.Fatal("speaker missing flag did not clear after switching to headset")
	}
	backend.audio <- []byte{0x33}
	receiveVoiceBytes(t, headset.writes, "recovered speaker playback")
}

func TestVoiceAudioAllowsCallWithNoDevicesAndRecoversOnRetry(t *testing.T) {
	backend := newFakeVoiceAudioBackend()
	runtime := newVoiceAudioRuntime(backend, backend.Submit, func() {})
	t.Cleanup(runtime.close)

	var attached atomic.Bool
	mic := newFakeVoiceCapture()
	speaker := newFakeVoicePlayback()
	runtime.devices = voiceDevices{
		openCapture: func(string) (voiceaudio.Capture, error) {
			if !attached.Load() {
				return nil, errors.New("no mic")
			}
			return mic, nil
		},
		openPlayback: func(string) (voiceaudio.Playback, error) {
			if !attached.Load() {
				return nil, errors.New("no speaker")
			}
			return speaker, nil
		},
	}

	settings := domain.DefaultSettings("")
	call := domain.VoiceCall{ID: "call-no-audio", PeerID: "peer", Status: domain.VoiceCallActive, Video: true}
	runtime.sync(call, settings)
	session := waitVoiceSession(t, runtime)
	if session.stopped() {
		t.Fatal("missing both audio devices unexpectedly ended the call")
	}
	if h := runtime.health(call.ID); !h.MicrophoneMissing || !h.SpeakerMissing {
		t.Fatalf("expected both devices missing, got %+v", h)
	}

	attached.Store(true)
	runtime.retryDevice(call.ID, "麦克风")
	runtime.retryDevice(call.ID, "扬声器")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		h := runtime.health(call.ID)
		if !h.MicrophoneMissing && !h.SpeakerMissing {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if h := runtime.health(call.ID); h.MicrophoneMissing || h.SpeakerMissing {
		t.Fatalf("retryDevice did not recover audio devices: %+v", h)
	}
	mic.frames <- make([]byte, domain.VoiceFrameBytes)
	receiveVoiceBytes(t, backend.sent, "retried mic frame")
	backend.audio <- []byte{0x77}
	receiveVoiceBytes(t, speaker.writes, "retried speaker frame")
}
