package voice

import (
	"math"
	"sync"
	"sync/atomic"
)

// ProcessingOptions controls the real-time voice call DSP pipeline.
type ProcessingOptions struct {
	EchoCancellation bool
	NoiseSuppression bool
}

// biquadHPF is a 2nd-order Butterworth high-pass filter at 80 Hz (16 kHz sample
// rate) that removes DC offset, AC mains hum, and desk rumble before AEC/NS.
type biquadHPF struct {
	b0, b1, b2 float64
	a1, a2     float64
	z1, z2     float64
}

func newHighPass80Hz() biquadHPF {
	const cutoff = 80.0
	k := math.Tan(math.Pi * cutoff / float64(SampleRate))
	norm := 1.0 / (1.0 + math.Sqrt2*k + k*k)
	return biquadHPF{
		b0: norm,
		b1: -2.0 * norm,
		b2: norm,
		a1: 2.0 * (k*k - 1.0) * norm,
		a2: (1.0 - math.Sqrt2*k + k*k) * norm,
	}
}

func (f *biquadHPF) reset() {
	f.z1, f.z2 = 0, 0
}

func (f *biquadHPF) process(x float64) float64 {
	y := f.b0*x + f.z1
	f.z1 = f.b1*x - f.a1*y + f.z2
	f.z2 = f.b2*x - f.a2*y
	return y
}

const renderRingCapacity = FrameSamples * 12 // 240 ms max queued far-end reference

// Processor runs real-time acoustic echo cancellation (PBFDAF + residual echo
// suppression) and spectral noise suppression (MMSE-LSA + MCRA) on 16 kHz mono
// 16-bit PCM frames with zero heap allocations on the audio hot path.
//
// FeedPlayback may be called from the speaker goroutine concurrently with
// ProcessCapture on the microphone goroutine, while SetOptions and ResetEcho
// may be called from any goroutine.
type Processor struct {
	echoEnabled  atomic.Bool
	noiseEnabled atomic.Bool
	resetEchoReq atomic.Bool
	resetAllReq  atomic.Bool

	// Thread-safe far-end playback reference FIFO (written by playbackLoop,
	// drained by captureLoop).
	renderMu    sync.Mutex
	renderRing  [renderRingCapacity]float64
	renderRead  int
	renderCount int

	// Capture-goroutine-owned DSP state (accessed only inside ProcessCapture).
	fft        realFFT512
	micHPF     biquadHPF
	refHPF     biquadHPF
	aec        aecFilter
	enhancer   spectralEnhancer
	wasActive  bool
	wasEcho    bool
	wasNoise   bool
	captureBuf [FrameSamples]float64
	refBuf     [FrameSamples]float64
	aecErrBuf  [dspHopSamples]float64
	outHopBuf  [dspHopSamples]float64
	resEchoPSD [dspBins]float64
}

func NewProcessor(opts ProcessingOptions) *Processor {
	p := &Processor{
		fft:    newRealFFT512(),
		micHPF: newHighPass80Hz(),
		refHPF: newHighPass80Hz(),
	}
	p.aec = newAECFilter(&p.fft)
	p.enhancer = newSpectralEnhancer(&p.fft)
	p.echoEnabled.Store(opts.EchoCancellation)
	p.noiseEnabled.Store(opts.NoiseSuppression)
	return p
}

func (p *Processor) SetOptions(opts ProcessingOptions) {
	if p == nil {
		return
	}
	p.echoEnabled.Store(opts.EchoCancellation)
	p.noiseEnabled.Store(opts.NoiseSuppression)
}

func (p *Processor) Options() ProcessingOptions {
	if p == nil {
		return ProcessingOptions{}
	}
	return ProcessingOptions{
		EchoCancellation: p.echoEnabled.Load(),
		NoiseSuppression: p.noiseEnabled.Load(),
	}
}

// ResetEcho clears adaptive echo state and queued playback references. Call
// this when the microphone or speaker device changes mid-call.
func (p *Processor) ResetEcho() {
	if p == nil {
		return
	}
	p.DiscardPlaybackReference()
	p.resetEchoReq.Store(true)
}

// Reset clears all DSP filter, noise, and playback reference state.
func (p *Processor) Reset() {
	if p == nil {
		return
	}
	p.DiscardPlaybackReference()
	p.resetAllReq.Store(true)
}

// DiscardPlaybackReference empties any queued speaker reference frames so that
// muting the microphone or pausing processing does not introduce stale delay.
func (p *Processor) DiscardPlaybackReference() {
	if p == nil {
		return
	}
	p.renderMu.Lock()
	p.renderRead = 0
	p.renderCount = 0
	p.renderMu.Unlock()
}

// FeedPlayback records one post-volume far-end PCM frame sent to the speaker so
// the echo canceller can model and remove its acoustic return from capture.
func (p *Processor) FeedPlayback(pcm []byte) {
	if p == nil || len(pcm) < 2 {
		return
	}
	if !p.echoEnabled.Load() {
		return
	}
	samples := len(pcm) / 2
	const invScale = 1.0 / 32768.0

	p.renderMu.Lock()
	if samples >= renderRingCapacity {
		// Keep only the most recent renderRingCapacity samples.
		start := samples - renderRingCapacity
		p.renderRead = 0
		p.renderCount = 0
		for i := start; i < samples; i++ {
			s := int16(uint16(pcm[i*2]) | uint16(pcm[i*2+1])<<8)
			p.renderRing[p.renderCount] = float64(s) * invScale
			p.renderCount++
		}
		p.renderMu.Unlock()
		return
	}
	// If backlog would overflow, advance read pointer to drop the oldest
	// samples and stay aligned with live speaker output.
	if overflow := p.renderCount + samples - renderRingCapacity; overflow > 0 {
		p.renderRead = (p.renderRead + overflow) % renderRingCapacity
		p.renderCount -= overflow
	}
	writePos := (p.renderRead + p.renderCount) % renderRingCapacity
	for i := range samples {
		s := int16(uint16(pcm[i*2]) | uint16(pcm[i*2+1])<<8)
		p.renderRing[writePos] = float64(s) * invScale
		writePos++
		if writePos == renderRingCapacity {
			writePos = 0
		}
	}
	p.renderCount += samples
	p.renderMu.Unlock()
}

func (p *Processor) popPlaybackSamples(dst []float64) {
	p.renderMu.Lock()
	avail := p.renderCount
	n := len(dst)
	if n > avail {
		n = avail
	}
	for i := range n {
		dst[i] = p.renderRing[p.renderRead]
		p.renderRead++
		if p.renderRead == renderRingCapacity {
			p.renderRead = 0
		}
	}
	p.renderCount -= n
	p.renderMu.Unlock()

	for i := n; i < len(dst); i++ {
		dst[i] = 0
	}
}

// ProcessCapture processes one signed 16-bit little-endian mono PCM capture
// frame in place. When both echo cancellation and noise suppression are
// disabled, pcm is left untouched.
func (p *Processor) ProcessCapture(pcm []byte) {
	if p == nil || len(pcm) < 2 {
		return
	}
	echoOn := p.echoEnabled.Load()
	noiseOn := p.noiseEnabled.Load()
	if !echoOn && !noiseOn {
		if p.wasActive {
			p.wasActive = false
			p.wasEcho = false
			p.wasNoise = false
			p.DiscardPlaybackReference()
		}
		return
	}

	if p.resetAllReq.Swap(false) || !p.wasActive {
		p.micHPF.reset()
		p.refHPF.reset()
		p.aec.reset()
		p.enhancer.reset()
		p.resEchoPSD = [dspBins]float64{}
	} else {
		if !echoOn && p.wasEcho {
			p.DiscardPlaybackReference()
			p.resEchoPSD = [dspBins]float64{}
		}
		if p.resetEchoReq.Swap(false) || (echoOn && !p.wasEcho) {
			p.refHPF.reset()
			p.aec.reset()
			p.resEchoPSD = [dspBins]float64{}
		}
		if noiseOn && !p.wasNoise {
			if !p.wasEcho {
				p.enhancer.reset()
			} else {
				p.enhancer.resetNoiseEstimate()
			}
		}
	}
	p.wasActive = true
	p.wasEcho = echoOn
	p.wasNoise = noiseOn

	totalSamples := len(pcm) / 2
	const invScale = 1.0 / 32768.0

	for offset := 0; offset < totalSamples; {
		chunk := totalSamples - offset
		if chunk > FrameSamples {
			chunk = FrameSamples
		}
		// Only full 10 ms hop multiples run through the STFT/PBFDAF path;
		// GoIM frames are always 320 samples (2 * 160).
		if chunk < dspHopSamples {
			break
		}
		hops := chunk / dspHopSamples
		samples := hops * dspHopSamples

		for i := range samples {
			idx := (offset + i) * 2
			s := int16(uint16(pcm[idx]) | uint16(pcm[idx+1])<<8)
			p.captureBuf[i] = p.micHPF.process(float64(s) * invScale)
		}
		if echoOn {
			p.popPlaybackSamples(p.refBuf[:samples])
			for i := range samples {
				p.refBuf[i] = p.refHPF.process(p.refBuf[i])
			}
		}

		for h := range hops {
			start := h * dspHopSamples
			micHop := p.captureBuf[start : start+dspHopSamples]
			var inForEnhancer []float64
			farOnly := false
			if echoOn {
				refHop := p.refBuf[start : start+dspHopSamples]
				farOnly = p.aec.processHop(micHop, refHop, p.aecErrBuf[:], &p.resEchoPSD)
				inForEnhancer = p.aecErrBuf[:]
			} else {
				inForEnhancer = micHop
			}

			p.enhancer.processHop(inForEnhancer, p.outHopBuf[:], noiseOn, echoOn, &p.resEchoPSD, farOnly)

			for i := range dspHopSamples {
				y := softLimit(p.outHopBuf[i])
				scaled := int32(math.Round(y * 32767.0))
				if scaled > 32767 {
					scaled = 32767
				} else if scaled < -32768 {
					scaled = -32768
				}
				idx := (offset + start + i) * 2
				sample := int16(scaled)
				pcm[idx] = byte(uint16(sample))
				pcm[idx+1] = byte(uint16(sample) >> 8)
			}
		}
		offset += samples
	}
}

// softLimit passes normal speech linearly up to 0.90 full scale and smoothly
// compresses rare peaks before G.711 mu-law encoding.
func softLimit(x float64) float64 {
	const knee = 0.90
	const headroom = 0.095
	ax := math.Abs(x)
	if ax <= knee {
		return x
	}
	limited := knee + headroom*math.Tanh((ax-knee)/headroom)
	if x < 0 {
		return -limited
	}
	return limited
}
