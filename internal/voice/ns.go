package voice

import "math"

const (
	nsWindowSize  = FrameSamples // 320 samples = 20 ms at 16 kHz (50% overlap with 160-sample hop)
	nsMinWindow   = 80           // 80 hops = 0.8 s minimum-statistics tracking window
	nsNoiseFloor  = 1e-10
	nsAlphaDD     = 0.98  // Ephraim-Malah decision-directed a priori SNR smoothing
	nsXiMin       = 0.003 // ~ -25 dB minimum a priori SNR
	nsGainFloorNS = 0.10  // -20 dB noise suppression floor (natural, avoids dead-air pumping)
	nsGainFloorEC = 0.025 // -32 dB floor when suppressing single-talk residual echo
)

// spectralEnhancer implements STFT-domain MMSE-LSA (Ephraim-Malah Log-Spectral
// Amplitude) noise suppression with MCRA minimum-statistics noise PSD tracking,
// unified with residual echo post-filtering in a single 50%-overlap STFT pass.
type spectralEnhancer struct {
	fft    *realFFT512
	window [nsWindowSize]float64

	// Analysis / overlap-add synthesis buffers.
	inRing      [nsWindowSize]float64
	outOverlap  [dspHopSamples]float64
	timeBuf     [dspFFTSize]float64
	spec        [dspBins]complex128
	gain        [dspBins]float64
	smoothGain  [dspBins]float64
	prevClean   [dspBins]float64
	smoothPow   [dspBins]float64
	minPow      [dspBins]float64
	tmpMinPow   [dspBins]float64
	speechProb  [dspBins]float64
	noisePSD    [dspBins]float64
	hopCount    uint64
	noiseHops   uint64
	minCounter  int
	initialized bool
	noiseInit   bool
}

func newSpectralEnhancer(fft *realFFT512) spectralEnhancer {
	e := spectralEnhancer{fft: fft}
	// Sqrt-Hann window of length 320 satisfies exact COLA at 50% (160-sample) hop:
	// sin^2(pi*(n+0.5)/320) + sin^2(pi*(n+160.5)/320) == 1.0 everywhere.
	for i := range nsWindowSize {
		e.window[i] = math.Sin(math.Pi * (float64(i) + 0.5) / float64(nsWindowSize))
	}
	for k := range dspBins {
		e.gain[k] = 1.0
		e.smoothGain[k] = 1.0
	}
	return e
}

func (e *spectralEnhancer) reset() {
	e.inRing = [nsWindowSize]float64{}
	e.outOverlap = [dspHopSamples]float64{}
	e.prevClean = [dspBins]float64{}
	e.smoothPow = [dspBins]float64{}
	e.minPow = [dspBins]float64{}
	e.tmpMinPow = [dspBins]float64{}
	e.speechProb = [dspBins]float64{}
	e.noisePSD = [dspBins]float64{}
	for k := range dspBins {
		e.gain[k] = 1.0
		e.smoothGain[k] = 1.0
	}
	e.hopCount = 0
	e.noiseHops = 0
	e.minCounter = 0
	e.initialized = false
	e.noiseInit = false
}

// resetNoiseEstimate re-initializes the MCRA noise floor tracker without
// clearing STFT overlap buffers, so enabling NS mid-call avoids clicks while
// warming up cleanly on the current room noise.
func (e *spectralEnhancer) resetNoiseEstimate() {
	e.smoothPow = [dspBins]float64{}
	e.minPow = [dspBins]float64{}
	e.tmpMinPow = [dspBins]float64{}
	e.speechProb = [dspBins]float64{}
	e.noisePSD = [dspBins]float64{}
	e.noiseHops = 0
	e.minCounter = 0
	e.noiseInit = false
}

// processHop runs one 10 ms (160-sample) STFT analysis-modification-synthesis
// hop. When both enableNS and enableRES are false, it reconstructs the signal
// with unity gain.
func (e *spectralEnhancer) processHop(
	inHop []float64,
	outHop []float64,
	enableNS bool,
	enableRES bool,
	resEchoPSD *[dspBins]float64,
	farOnly bool,
) {
	// Shift analysis buffer by 160 samples.
	copy(e.inRing[:dspHopSamples], e.inRing[dspHopSamples:])
	copy(e.inRing[dspHopSamples:], inHop[:dspHopSamples])

	// Apply analysis window and zero-pad to 512 samples.
	for i := range nsWindowSize {
		e.timeBuf[i] = e.inRing[i] * e.window[i]
	}
	for i := nsWindowSize; i < dspFFTSize; i++ {
		e.timeBuf[i] = 0
	}
	e.fft.forward(&e.timeBuf, &e.spec)

	e.hopCount++

	if enableNS || enableRES {
		e.updateAndComputeGain(enableNS, enableRES, resEchoPSD, farOnly)
		for k := range dspBins {
			g := e.smoothGain[k]
			c := e.spec[k]
			e.spec[k] = complex(real(c)*g, imag(c)*g)
		}
	} else {
		for k := range dspBins {
			c := e.spec[k]
			e.prevClean[k] = real(c)*real(c) + imag(c)*imag(c)
		}
	}

	// Inverse FFT and overlap-add synthesis with sqrt-Hann window.
	e.fft.inverse(&e.spec, &e.timeBuf)
	for i := range dspHopSamples {
		outHop[i] = e.outOverlap[i] + e.timeBuf[i]*e.window[i]
		e.outOverlap[i] = e.timeBuf[i+dspHopSamples] * e.window[i+dspHopSamples]
	}
}

func (e *spectralEnhancer) updateAndComputeGain(
	enableNS bool,
	enableRES bool,
	resEchoPSD *[dspBins]float64,
	farOnly bool,
) {
	if !e.initialized {
		for k := range dspBins {
			c := e.spec[k]
			p := real(c)*real(c) + imag(c)*imag(c) + nsNoiseFloor
			e.prevClean[k] = p
		}
		e.initialized = true
	}

	// 1. Update MCRA noise PSD estimate when NS is enabled.
	if enableNS {
		if !e.noiseInit {
			for k := range dspBins {
				c := e.spec[k]
				p := real(c)*real(c) + imag(c)*imag(c) + nsNoiseFloor
				e.smoothPow[k] = p
				e.minPow[k] = p
				e.tmpMinPow[k] = p
				e.noisePSD[k] = p
			}
			e.noiseInit = true
			e.noiseHops = 0
			e.minCounter = 0
		}
		e.noiseHops++
		e.minCounter++
		resetWindow := e.minCounter >= nsMinWindow
		if resetWindow {
			e.minCounter = 0
		}

		// Fast warm-up during the first 12 hops (120 ms) so initial room noise
		// settles quickly when a call connects or NS is toggled on mid-call.
		warmup := e.noiseHops <= 12

		for k := range dspBins {
			c := e.spec[k]
			yPow := real(c)*real(c) + imag(c)*imag(c) + nsNoiseFloor

			// Smoothed noisy power spectrum.
			s := 0.80*e.smoothPow[k] + 0.20*yPow
			e.smoothPow[k] = s

			// Sliding local minimum tracker (tracks noise floor beneath speech).
			if resetWindow {
				// Allow noise floor to rise gently if the environment became noisier.
				e.minPow[k] = math.Min(e.tmpMinPow[k], s)
				e.tmpMinPow[k] = s
			} else {
				if s < e.minPow[k] {
					e.minPow[k] = s
				}
				if s < e.tmpMinPow[k] {
					e.tmpMinPow[k] = s
				}
			}

			// Speech-presence ratio relative to minimum statistics floor.
			// Use a tighter threshold in primary voice bands (100-3500 Hz, bins 3..112)
			// so quiet consonants and vowels are preserved cleanly.
			delta := 3.2
			if k >= 3 && k <= 112 {
				delta = 2.0
			}
			ratio := s / (e.minPow[k] + nsNoiseFloor)
			instSpeech := 0.0
			if ratio > delta {
				instSpeech = 1.0
			} else if ratio > 1.25 {
				instSpeech = (ratio - 1.25) / (delta - 1.25)
			}
			pSpeech := 0.72*e.speechProb[k] + 0.28*instSpeech
			e.speechProb[k] = pSpeech

			// Noise PSD update freezes on speech bins (alpha -> 0.995) and tracks
			// steady background noise smoothly on non-speech bins (alpha -> 0.86).
			var alphaD float64
			if warmup && pSpeech < 0.65 {
				alphaD = 0.65
			} else {
				alphaD = 0.86 + 0.135*pSpeech
			}
			e.noisePSD[k] = alphaD*e.noisePSD[k] + (1.0-alphaD)*yPow
			// Never let noisePSD collapse orders of magnitude below minPow.
			if e.noisePSD[k] < 0.5*e.minPow[k] {
				e.noisePSD[k] = 0.5 * e.minPow[k]
			}
		}
	}

	// 2. Compute Ephraim-Malah MMSE-LSA gain per frequency bin.
	for k := range dspBins {
		c := e.spec[k]
		yPow := real(c)*real(c) + imag(c)*imag(c)

		var lambda float64
		var resPow float64
		if enableNS {
			lambda += e.noisePSD[k]
		}
		if enableRES && resEchoPSD != nil {
			resPow = resEchoPSD[k]
			lambda += resPow
		}

		if lambda <= nsNoiseFloor {
			e.gain[k] = 1.0
			e.prevClean[k] = yPow
			continue
		}

		// A posteriori SNR gamma and decision-directed a priori SNR xi.
		gamma := yPow / (lambda + nsNoiseFloor)
		if gamma > 1000.0 {
			gamma = 1000.0
		}
		excess := gamma - 1.0
		if excess < 0 {
			excess = 0
		}
		xi := nsAlphaDD*(e.prevClean[k]/(lambda+nsNoiseFloor)) + (1.0-nsAlphaDD)*excess
		if xi < nsXiMin {
			xi = nsXiMin
		} else if xi > 1000.0 {
			xi = 1000.0
		}

		xiFactor := xi / (1.0 + xi)
		v := xiFactor * gamma
		gLSA := xiFactor * math.Exp(0.5*expInt1(v))
		if math.IsNaN(gLSA) || gLSA > 1.0 {
			gLSA = 1.0
		}

		floor := nsGainFloorNS
		noiseLevel := 0.0
		if enableNS {
			noiseLevel = e.noisePSD[k]
		}
		if enableRES && (farOnly || resPow > 2.0*noiseLevel) {
			floor = nsGainFloorEC
		}
		if gLSA < floor {
			gLSA = floor
		}
		e.gain[k] = gLSA
	}

	// 3. Mild cross-frequency smoothing suppresses isolated spectral peaks
	// ("musical noise") without blurring vocal formants.
	e.smoothGain[0] = e.gain[0]
	e.smoothGain[dspBins-1] = e.gain[dspBins-1]
	for k := 1; k < dspBins-1; k++ {
		g := 0.15*e.gain[k-1] + 0.70*e.gain[k] + 0.15*e.gain[k+1]
		e.smoothGain[k] = g
	}
	for k := range dspBins {
		c := e.spec[k]
		yPow := real(c)*real(c) + imag(c)*imag(c)
		g := e.smoothGain[k]
		e.prevClean[k] = g * g * yPow
	}
}

// expInt1 approximates the exponential integral E1(x) = integral_x^inf (e^-t / t) dt
// for x > 0 using Abramowitz & Stegun 5.1.53 and 5.1.56 (max error < 2e-7).
func expInt1(x float64) float64 {
	if x < 1e-8 {
		x = 1e-8
	}
	if x <= 1.0 {
		return -math.Log(x) - 0.57721566 +
			x*(0.99999193+x*(-0.24991055+x*(0.05519968+x*(-0.00976004+x*0.00107857))))
	}
	if x > 40.0 {
		return 0
	}
	num := (((x+8.5733287401)*x+18.0590169730)*x+8.6347608925)*x + 0.2677737343
	den := (((x+9.5733223454)*x+25.6329561486)*x+21.0996530827)*x + 3.9584969228
	return (math.Exp(-x) / x) * (num / den)
}
