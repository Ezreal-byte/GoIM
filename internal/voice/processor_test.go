package voice

import (
	"bytes"
	"math"
	"math/cmplx"
	"math/rand"
	"sync"
	"testing"
)

func TestRealFFT512RoundTripAndMatchesDFT(t *testing.T) {
	fft := newRealFFT512()
	rng := rand.New(rand.NewSource(42))
	var input, roundTrip [dspFFTSize]float64
	for i := range input {
		input[i] = rng.Float64()*2 - 1
	}

	var spec [dspBins]complex128
	fft.forward(&input, &spec)

	// Spot-check selected bins against exact naive DFT.
	for _, k := range []int{0, 1, 7, 64, 128, 255, 256} {
		var exact complex128
		for n := range dspFFTSize {
			angle := -2 * math.Pi * float64(k*n) / float64(dspFFTSize)
			exact += complex(input[n]*math.Cos(angle), input[n]*math.Sin(angle))
		}
		if diff := cmplx.Abs(spec[k] - exact); diff > 1e-10 {
			t.Fatalf("bin %d mismatch: got %v want %v (diff=%g)", k, spec[k], exact, diff)
		}
	}

	fft.inverse(&spec, &roundTrip)
	for i := range input {
		if diff := math.Abs(roundTrip[i] - input[i]); diff > 1e-11 {
			t.Fatalf("round-trip sample %d mismatch: got %g want %g (diff=%g)", i, roundTrip[i], input[i], diff)
		}
	}
}

func TestHighPass80HzRejectsDCAndPassesSpeech(t *testing.T) {
	hpf := newHighPass80Hz()
	// Feed DC + 1 kHz sine and measure steady-state response.
	var dcOut, toneOut, toneIn float64
	for n := range 4000 {
		yDC := hpf.process(0.5)
		if n >= 2000 {
			dcOut += yDC * yDC
		}
	}
	dcRMS := math.Sqrt(dcOut / 2000)
	if dcRMS > 1e-4 {
		t.Fatalf("DC leakage too high: rms=%g", dcRMS)
	}

	hpf.reset()
	for n := range 4000 {
		x := 0.5 * math.Sin(2*math.Pi*1000*float64(n)/float64(SampleRate))
		y := hpf.process(x)
		if n >= 1000 {
			toneIn += x * x
			toneOut += y * y
		}
	}
	gainDB := 10 * math.Log10(toneOut/toneIn)
	if math.Abs(gainDB) > 0.25 {
		t.Fatalf("1 kHz passband gain = %.3f dB, want ~0 dB", gainDB)
	}
}

func TestProcessorPassThroughWhenDisabled(t *testing.T) {
	p := NewProcessor(ProcessingOptions{EchoCancellation: false, NoiseSuppression: false})
	frame := make([]byte, PCMFrameBytes)
	for i := range FrameSamples {
		s := int16((i*7919)%30000 - 15000)
		frame[i*2] = byte(uint16(s))
		frame[i*2+1] = byte(uint16(s) >> 8)
	}
	want := append([]byte(nil), frame...)
	p.FeedPlayback(frame)
	p.ProcessCapture(frame)
	if !bytes.Equal(frame, want) {
		t.Fatal("disabled processor modified PCM frame")
	}
}

func TestProcessorNoiseSuppressionAttenuatesSteadyNoiseAndPreservesSpeech(t *testing.T) {
	p := NewProcessor(ProcessingOptions{EchoCancellation: false, NoiseSuppression: true})
	rng := rand.New(rand.NewSource(7))

	// Generate realistic steady room/fan noise (~ -24 dBFS, colored slightly toward low-mid).
	const noiseFrames = 90 // 1.8 s
	var prev float64
	nextNoise := func() float64 {
		w := rng.NormFloat64() * 0.045
		prev = 0.35*prev + 0.65*w
		return prev
	}

	var inNoisePow, outNoisePow float64
	frame := make([]byte, PCMFrameBytes)
	for f := range noiseFrames {
		var inSamples [FrameSamples]float64
		for i := range FrameSamples {
			inSamples[i] = nextNoise()
		}
		floatToPCM16(frame, inSamples[:])
		p.ProcessCapture(frame)
		if f >= 45 { // after noise floor convergence
			inNoisePow += slicePower(inSamples[:])
			outNoisePow += pcmPower(frame)
		}
	}
	noiseReductionDB := 10 * math.Log10(inNoisePow/(outNoisePow+1e-12))
	t.Logf("steady noise attenuation = %.2f dB", noiseReductionDB)
	if noiseReductionDB < 13.0 {
		t.Fatalf("steady noise attenuation = %.2f dB, want >= 13.0 dB", noiseReductionDB)
	}

	// Now inject a speech-like harmonic vowel burst (~ -10 dBFS) on top of the same noise.
	const speechFrames = 40 // 0.8 s
	var cleanSpeechPow, outSpeechPow float64
	sampleIdx := 0
	for f := range speechFrames {
		var clean, mixed [FrameSamples]float64
		for i := range FrameSamples {
			ts := float64(sampleIdx) / float64(SampleRate)
			env := 0.5 * (1 - math.Cos(2*math.Pi*float64(sampleIdx)/float64(speechFrames*FrameSamples)))
			voice := env * (0.24*math.Sin(2*math.Pi*190*ts) +
				0.18*math.Sin(2*math.Pi*380*ts) +
				0.12*math.Sin(2*math.Pi*760*ts) +
				0.08*math.Sin(2*math.Pi*1520*ts))
			clean[i] = voice
			mixed[i] = voice + nextNoise()
			sampleIdx++
		}
		floatToPCM16(frame, mixed[:])
		p.ProcessCapture(frame)
		if f >= 5 && f < speechFrames-5 {
			cleanSpeechPow += slicePower(clean[:])
			outSpeechPow += pcmPower(frame)
		}
	}
	retention := outSpeechPow / (cleanSpeechPow + 1e-12)
	t.Logf("speech energy retention ratio = %.3f", retention)
	if retention < 0.65 || retention > 1.35 {
		t.Fatalf("speech energy retention = %.3f, want in [0.65, 1.35]", retention)
	}
}

func TestProcessorEchoCancellationConvergesOnDelayedRoomEcho(t *testing.T) {
	runEchoScenario := func(t *testing.T, delaySamples int, minERLE float64) {
		t.Helper()
		p := NewProcessor(ProcessingOptions{EchoCancellation: true, NoiseSuppression: false})
		rng := rand.New(rand.NewSource(101 + int64(delaySamples)))

		// Build a realistic acoustic room impulse response: pure delay + decaying multi-tap tail.
		const tailLen = 400 // 25 ms room reverb tail after main delay
		rir := make([]float64, delaySamples+tailLen)
		rir[delaySamples] = 0.55
		rir[delaySamples+19] = -0.22
		rir[delaySamples+57] = 0.14
		for i := 1; i < tailLen; i++ {
			rir[delaySamples+i] += rng.NormFloat64() * 0.03 * math.Exp(-float64(i)/110.0)
		}

		const totalFrames = 180 // 3.6 s of far-end speech-like signal
		totalSamples := totalFrames * FrameSamples
		far := generateSpeechLikeSignal(rng, totalSamples, 165.0)
		echo := convolve(far, rir)

		refPCM := make([]byte, PCMFrameBytes)
		micPCM := make([]byte, PCMFrameBytes)
		var micPow, resPow float64
		for f := range totalFrames {
			start := f * FrameSamples
			floatToPCM16(refPCM, far[start:start+FrameSamples])
			floatToPCM16(micPCM, echo[start:start+FrameSamples])

			p.FeedPlayback(refPCM)
			p.ProcessCapture(micPCM)

			if f >= 100 { // measure after 2.0 s adaptation
				micPow += slicePower(echo[start : start+FrameSamples])
				resPow += pcmPower(micPCM)
			}
		}
		erleDB := 10 * math.Log10(micPow/(resPow+1e-12))
		t.Logf("delay=%dms (%d samples) ERLE = %.2f dB", delaySamples*1000/SampleRate, delaySamples, erleDB)
		if erleDB < minERLE {
			t.Fatalf("delay=%dms ERLE = %.2f dB, want >= %.2f dB", delaySamples*1000/SampleRate, erleDB, minERLE)
		}
	}

	t.Run("typical_85ms_desktop_echo", func(t *testing.T) {
		runEchoScenario(t, 1360, 18.0)
	})
	t.Run("long_180ms_buffered_echo", func(t *testing.T) {
		runEchoScenario(t, 2880, 16.0)
	})
}

func TestProcessorEchoCancellationPreservesNearEndDuringDoubleTalk(t *testing.T) {
	p := NewProcessor(ProcessingOptions{EchoCancellation: true, NoiseSuppression: true})
	rng := rand.New(rand.NewSource(2026))

	const delay = 960 // 60 ms
	rir := make([]float64, delay+240)
	rir[delay] = 0.50
	rir[delay+23] = -0.18
	rir[delay+71] = 0.10

	const totalFrames = 200 // 4.0 s
	totalSamples := totalFrames * FrameSamples
	far := generateSpeechLikeSignal(rng, totalSamples, 150.0)
	echo := convolve(far, rir)
	near := generateSpeechLikeSignal(rng, totalSamples, 260.0)

	refPCM := make([]byte, PCMFrameBytes)
	micPCM := make([]byte, PCMFrameBytes)
	var micBuf [FrameSamples]float64

	var nearRefPow, dtOutPow, postMicPow, postResPow float64
	for f := range totalFrames {
		start := f * FrameSamples
		floatToPCM16(refPCM, far[start:start+FrameSamples])

		// Frames 100..149: simultaneous double-talk (far echo + near speech).
		doubleTalk := f >= 100 && f < 150
		for i := range FrameSamples {
			s := echo[start+i] + rng.NormFloat64()*0.004
			if doubleTalk {
				s += near[start+i] * 0.9
			}
			micBuf[i] = s
		}
		floatToPCM16(micPCM, micBuf[:])
		p.FeedPlayback(refPCM)
		p.ProcessCapture(micPCM)

		if f >= 108 && f < 146 {
			for i := range FrameSamples {
				nv := near[start+i] * 0.9
				nearRefPow += nv * nv
			}
			dtOutPow += pcmPower(micPCM)
		}
		if f >= 165 {
			postMicPow += slicePower(echo[start : start+FrameSamples])
			postResPow += pcmPower(micPCM)
		}
	}

	dtRetention := dtOutPow / (nearRefPow + 1e-12)
	postERLE := 10 * math.Log10(postMicPow/(postResPow+1e-12))
	t.Logf("double-talk near-end retention=%.3f, post-double-talk ERLE=%.2f dB", dtRetention, postERLE)
	if dtRetention < 0.45 {
		t.Fatalf("near-end speech overly suppressed during double-talk: retention=%.3f", dtRetention)
	}
	if postERLE < 15.0 {
		t.Fatalf("AEC diverged after double-talk: post-ERLE=%.2f dB, want >= 15.0 dB", postERLE)
	}
}

func TestProcessorResetEchoHandlesMidCallPathChange(t *testing.T) {
	p := NewProcessor(ProcessingOptions{EchoCancellation: true, NoiseSuppression: false})
	rng := rand.New(rand.NewSource(77))

	runPhase := func(delay int, frames int) float64 {
		rir := make([]float64, delay+120)
		rir[delay] = 0.55
		rir[delay+17] = -0.15
		far := generateSpeechLikeSignal(rng, frames*FrameSamples, 180.0)
		echo := convolve(far, rir)
		refPCM := make([]byte, PCMFrameBytes)
		micPCM := make([]byte, PCMFrameBytes)
		var micPow, resPow float64
		for f := range frames {
			s := f * FrameSamples
			floatToPCM16(refPCM, far[s:s+FrameSamples])
			floatToPCM16(micPCM, echo[s:s+FrameSamples])
			p.FeedPlayback(refPCM)
			p.ProcessCapture(micPCM)
			if f >= frames-40 {
				micPow += slicePower(echo[s : s+FrameSamples])
				resPow += pcmPower(micPCM)
			}
		}
		return 10 * math.Log10(micPow/(resPow+1e-12))
	}

	erle1 := runPhase(1200, 120)
	p.ResetEcho()
	erle2 := runPhase(480, 120)
	t.Logf("before reset ERLE=%.2f dB, after ResetEcho & device switch ERLE=%.2f dB", erle1, erle2)
	if erle1 < 16.0 || erle2 < 16.0 {
		t.Fatalf("ERLE before=%.2f dB after=%.2f dB, want >= 16.0 dB both", erle1, erle2)
	}
}

func TestProcessorZeroAllocationsOnHotPath(t *testing.T) {
	p := NewProcessor(ProcessingOptions{EchoCancellation: true, NoiseSuppression: true})
	ref := make([]byte, PCMFrameBytes)
	mic := make([]byte, PCMFrameBytes)
	for i := range FrameSamples {
		s := int16(8000 * math.Sin(2*math.Pi*440*float64(i)/float64(SampleRate)))
		ref[i*2], ref[i*2+1] = byte(uint16(s)), byte(uint16(s)>>8)
		mic[i*2], mic[i*2+1] = byte(uint16(s/2)), byte(uint16(s/2)>>8)
	}
	// Warm up once.
	p.FeedPlayback(ref)
	p.ProcessCapture(mic)

	allocs := testing.AllocsPerRun(50, func() {
		p.FeedPlayback(ref)
		p.ProcessCapture(mic)
	})
	if allocs != 0 {
		t.Fatalf("hot path allocated %.1f objects/frame, want 0", allocs)
	}
}

func TestProcessorConcurrentFeedProcessAndToggle(t *testing.T) {
	p := NewProcessor(ProcessingOptions{EchoCancellation: true, NoiseSuppression: true})
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		buf := make([]byte, PCMFrameBytes)
		for i := range 200 {
			buf[0] = byte(i)
			p.FeedPlayback(buf)
		}
	}()
	go func() {
		defer wg.Done()
		buf := make([]byte, PCMFrameBytes)
		for i := range 200 {
			buf[0] = byte(i)
			p.ProcessCapture(buf)
		}
	}()
	go func() {
		defer wg.Done()
		for i := range 100 {
			p.SetOptions(ProcessingOptions{
				EchoCancellation: i%2 == 0,
				NoiseSuppression: i%3 != 0,
			})
			if i%17 == 0 {
				p.ResetEcho()
			}
		}
	}()
	wg.Wait()
}

func TestProcessorEnableNoiseMidCallWhileAECActiveWarmsUpNoiseFloor(t *testing.T) {
	p := NewProcessor(ProcessingOptions{EchoCancellation: true, NoiseSuppression: false})
	rng := rand.New(rand.NewSource(99))

	// Run 30 silent frames with only AEC enabled so enhancer.initialized is true
	// and hopCount is well past the initial 12-hop warmup window.
	silence := make([]byte, PCMFrameBytes)
	for range 30 {
		p.FeedPlayback(silence)
		p.ProcessCapture(silence)
	}

	// Enable noise suppression mid-call and feed steady room noise.
	p.SetOptions(ProcessingOptions{EchoCancellation: true, NoiseSuppression: true})
	var prev float64
	nextNoise := func() float64 {
		w := rng.NormFloat64() * 0.045
		prev = 0.35*prev + 0.65*w
		return prev
	}
	var inPow, outPow float64
	frame := make([]byte, PCMFrameBytes)
	for f := range 60 {
		var samples [FrameSamples]float64
		for i := range FrameSamples {
			samples[i] = nextNoise()
		}
		floatToPCM16(frame, samples[:])
		p.FeedPlayback(silence)
		p.ProcessCapture(frame)
		if f >= 30 {
			inPow += slicePower(samples[:])
			outPow += pcmPower(frame)
		}
	}
	reductionDB := 10 * math.Log10(inPow/(outPow+1e-12))
	t.Logf("mid-call NS activation noise attenuation = %.2f dB", reductionDB)
	if reductionDB < 13.0 {
		t.Fatalf("mid-call NS attenuation = %.2f dB, want >= 13.0 dB", reductionDB)
	}
}

func TestProcessorLeakFactorTracksResidualAndDisablingAECDiscardsReference(t *testing.T) {
	p := NewProcessor(ProcessingOptions{EchoCancellation: true, NoiseSuppression: true})
	rng := rand.New(rand.NewSource(314))

	const delay = 640
	rir := make([]float64, delay+64)
	rir[delay] = 0.55
	const totalFrames = 140
	far := generateSpeechLikeSignal(rng, totalFrames*FrameSamples, 175.0)
	echo := convolve(far, rir)
	refPCM := make([]byte, PCMFrameBytes)
	micPCM := make([]byte, PCMFrameBytes)
	for f := range totalFrames {
		s := f * FrameSamples
		floatToPCM16(refPCM, far[s:s+FrameSamples])
		floatToPCM16(micPCM, echo[s:s+FrameSamples])
		p.FeedPlayback(refPCM)
		p.ProcessCapture(micPCM)
	}
	if p.aec.leakFactor >= 0.40 {
		t.Fatalf("leakFactor = %.3f after linear convergence, expected < 0.40 (residual error power tracking)", p.aec.leakFactor)
	}

	// Queue extra playback reference, then disable AEC while keeping NS enabled.
	p.FeedPlayback(refPCM)
	p.SetOptions(ProcessingOptions{EchoCancellation: false, NoiseSuppression: true})
	p.ProcessCapture(micPCM)
	p.renderMu.Lock()
	queued := p.renderCount
	p.renderMu.Unlock()
	if queued != 0 {
		t.Fatalf("stale playback reference remained queued after disabling AEC: %d samples", queued)
	}
}

func BenchmarkProcessorFullAECAndNS20msFrame(b *testing.B) {
	p := NewProcessor(ProcessingOptions{EchoCancellation: true, NoiseSuppression: true})
	ref := make([]byte, PCMFrameBytes)
	mic := make([]byte, PCMFrameBytes)
	for i := range FrameSamples {
		s := int16(9000 * math.Sin(2*math.Pi*300*float64(i)/float64(SampleRate)))
		ref[i*2], ref[i*2+1] = byte(uint16(s)), byte(uint16(s)>>8)
		mic[i*2], mic[i*2+1] = byte(uint16(s/2)), byte(uint16(s/2)>>8)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		p.FeedPlayback(ref)
		p.ProcessCapture(mic)
	}
}

func generateSpeechLikeSignal(rng *rand.Rand, n int, f0 float64) []float64 {
	out := make([]float64, n)
	var ar1, ar2 float64
	for i := range n {
		ts := float64(i) / float64(SampleRate)
		// Syllable-like amplitude modulation (~3.5 Hz) with realistic pauses.
		mod := 0.55 + 0.45*math.Sin(2*math.Pi*3.3*ts)
		if math.Sin(2*math.Pi*1.1*ts) < -0.65 {
			mod *= 0.15
		}
		// Colored broadband excitation + speech harmonics.
		exc := rng.NormFloat64() * 0.14
		ar := 0.72*ar1 - 0.25*ar2 + exc
		ar2, ar1 = ar1, ar
		harm := 0.18*math.Sin(2*math.Pi*f0*ts) +
			0.12*math.Sin(2*math.Pi*2*f0*ts) +
			0.08*math.Sin(2*math.Pi*3*f0*ts)
		out[i] = mod * (ar + harm)
	}
	return out
}

func convolve(x, h []float64) []float64 {
	out := make([]float64, len(x))
	for i := range x {
		var sum float64
		maxK := len(h)
		if i+1 < maxK {
			maxK = i + 1
		}
		for k := range maxK {
			if h[k] != 0 {
				sum += h[k] * x[i-k]
			}
		}
		out[i] = sum
	}
	return out
}

func floatToPCM16(dst []byte, src []float64) {
	for i, v := range src {
		scaled := int32(math.Round(v * 32767.0))
		if scaled > 32767 {
			scaled = 32767
		} else if scaled < -32768 {
			scaled = -32768
		}
		s := int16(scaled)
		dst[i*2] = byte(uint16(s))
		dst[i*2+1] = byte(uint16(s) >> 8)
	}
}

func slicePower(s []float64) float64 {
	var sum float64
	for _, v := range s {
		sum += v * v
	}
	return sum
}

func pcmPower(pcm []byte) float64 {
	var sum float64
	const inv = 1.0 / 32768.0
	for i := 0; i+1 < len(pcm); i += 2 {
		s := float64(int16(uint16(pcm[i])|uint16(pcm[i+1])<<8)) * inv
		sum += s * s
	}
	return sum
}
