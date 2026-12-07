package voice

import "math"

const (
	dspHopSamples = FrameSamples / 2           // 160 samples = 10 ms at 16 kHz
	aecOverlap    = dspFFTSize - dspHopSamples // 352 samples overlap-save history
	aecPartitions = 26                         // 26 * 10 ms = 260 ms echo tail & buffer coverage
	aecConstrainN = 6                          // partitions time-constrained per 10 ms hop
)

// aecFilter implements a two-path (main + shadow) Partitioned Block
// Frequency-Domain Adaptive Filter (PBFDAF) with divergence protection and
// online residual echo power estimation.
type aecFilter struct {
	fft *realFFT512

	refBuf  [dspFFTSize]float64
	xRing   [aecPartitions][dspBins]complex128
	xPow    [dspBins]float64
	wMain   [aecPartitions][dspBins]complex128
	wShadow [aecPartitions][dspBins]complex128

	head         int
	hopCount     uint64
	constrainIdx int

	// Preallocated scratch buffers for zero-allocation hot path.
	yMainSpec   [dspBins]complex128
	yShadowSpec [dspBins]complex128
	yValidSpec  [dspBins]complex128
	eSpec       [dspBins]complex128
	timeScratch [dspFFTSize]float64
	yMainTime   [dspHopSamples]float64
	yShadowTime [dspHopSamples]float64
	eMainTime   [dspHopSamples]float64
	eShadowTime [dspHopSamples]float64

	// Smoothed energy trackers for two-path switching and residual estimation.
	smoothMic     float64
	smoothMain    float64
	smoothShadow  float64
	smoothRef     float64
	leakFactor    float64
	farEndActive  float64
	echoPowSmooth [dspBins]float64
	errPowSmooth  [dspBins]float64
}

func newAECFilter(fft *realFFT512) aecFilter {
	return aecFilter{
		fft:        fft,
		leakFactor: 0.25,
	}
}

func (a *aecFilter) reset() {
	a.refBuf = [dspFFTSize]float64{}
	a.xRing = [aecPartitions][dspBins]complex128{}
	a.xPow = [dspBins]float64{}
	a.wMain = [aecPartitions][dspBins]complex128{}
	a.wShadow = [aecPartitions][dspBins]complex128{}
	a.head = 0
	a.hopCount = 0
	a.constrainIdx = 0
	a.smoothMic = 0
	a.smoothMain = 0
	a.smoothShadow = 0
	a.smoothRef = 0
	a.leakFactor = 0.25
	a.farEndActive = 0
	a.echoPowSmooth = [dspBins]float64{}
	a.errPowSmooth = [dspBins]float64{}
}

// processHop cancels acoustic echo from one 10 ms (160-sample) capture subframe
// given the corresponding 10 ms far-end render subframe. It writes the linear
// residual into outErr and populates resEchoPSD with an estimate of the
// uncancelled residual echo power per STFT bin for post-filtering. It returns
// true when far-end echo activity is significant (so post-filter may apply a
// deeper floor during single-talk).
func (a *aecFilter) processHop(
	micHop []float64,
	refHop []float64,
	outErr []float64,
	resEchoPSD *[dspBins]float64,
) (farOnly bool) {
	// 1. Shift overlap-save reference buffer and compute new partition spectrum.
	copy(a.refBuf[:aecOverlap], a.refBuf[dspHopSamples:])
	copy(a.refBuf[aecOverlap:], refHop[:dspHopSamples])

	prevSlot := a.head
	a.head = (a.head + 1) % aecPartitions

	// Subtract oldest slot power if we are overwriting it.
	oldSpec := &a.xRing[a.head]
	for k := range dspBins {
		c := oldSpec[k]
		p := real(c)*real(c) + imag(c)*imag(c)
		if a.xPow[k] > p {
			a.xPow[k] -= p
		} else {
			a.xPow[k] = 0
		}
	}

	newSpec := &a.xRing[a.head]
	a.fft.forward(&a.refBuf, newSpec)
	for k := range dspBins {
		c := newSpec[k]
		a.xPow[k] += real(c)*real(c) + imag(c)*imag(c)
	}
	a.hopCount++
	if a.hopCount%64 == 0 {
		a.recomputeXPow()
	}
	_ = prevSlot

	// 2. Frequency-domain partitioned convolution for both main and shadow filters.
	a.yMainSpec = [dspBins]complex128{}
	a.yShadowSpec = [dspBins]complex128{}
	for p := range aecPartitions {
		slot := a.head - p
		if slot < 0 {
			slot += aecPartitions
		}
		xP := &a.xRing[slot]
		wM := &a.wMain[p]
		wS := &a.wShadow[p]
		for k := range dspBins {
			xk := xP[k]
			a.yMainSpec[k] += wM[k] * xk
			a.yShadowSpec[k] += wS[k] * xk
		}
	}

	// 3. Transform echo estimates to time domain (keep valid last 160 samples).
	a.fft.inverse(&a.yMainSpec, &a.timeScratch)
	copy(a.yMainTime[:], a.timeScratch[aecOverlap:])

	a.fft.inverse(&a.yShadowSpec, &a.timeScratch)
	copy(a.yShadowTime[:], a.timeScratch[aecOverlap:])

	// 4. Compute time-domain errors and energies.
	var micE, mainE, shadowE, refE float64
	for i := range dspHopSamples {
		m := micHop[i]
		r := refHop[i]
		em := m - a.yMainTime[i]
		es := m - a.yShadowTime[i]
		a.eMainTime[i] = em
		a.eShadowTime[i] = es
		micE += m * m
		mainE += em * em
		shadowE += es * es
		refE += r * r
	}

	// Track far-end energy across the echo tail window.
	var totalRefSpec float64
	for k := range dspBins {
		totalRefSpec += a.xPow[k]
	}
	avgRefBin := totalRefSpec / float64(dspBins)

	if refE > a.smoothRef {
		a.smoothRef = 0.5*a.smoothRef + 0.5*refE
	} else {
		a.smoothRef = 0.96*a.smoothRef + 0.04*refE
	}
	a.smoothMic = 0.85*a.smoothMic + 0.15*micE
	a.smoothMain = 0.85*a.smoothMain + 0.15*mainE
	a.smoothShadow = 0.85*a.smoothShadow + 0.15*shadowE

	const refActiveThreshold = 1e-7
	farPresent := avgRefBin > 1e-5 || a.smoothRef > refActiveThreshold
	if farPresent {
		a.farEndActive = 0.7*a.farEndActive + 0.3
	} else {
		a.farEndActive *= 0.92
	}

	// 5. Adapt shadow filter aggressively when far-end has energy.
	if farPresent {
		// Guard against runaway shadow filter during strong near-end bursts.
		if shadowE > 4.0*micE+1e-6 {
			a.copyMainToShadow()
			copy(a.eShadowTime[:], a.eMainTime[:])
			shadowE = mainE
		}

		// Step size adapts down automatically when error is much larger than
		// expected (strong near-end double-talk).
		muShadow := 0.75
		if shadowE > 1.25*micE && a.smoothMain < 0.7*a.smoothMic {
			muShadow = 0.15
		}
		a.adaptFilter(&a.wShadow, a.eShadowTime[:], muShadow, avgRefBin)
	}

	// 6. Two-path shadow -> main transfer & double-talk / divergence protection.
	if farPresent {
		if a.smoothShadow < 0.88*a.smoothMain && a.smoothShadow < 0.92*a.smoothMic && shadowE < mainE {
			a.copyShadowToMain()
			copy(a.eMainTime[:], a.eShadowTime[:])
			copy(a.yMainTime[:], a.yShadowTime[:])
			mainE = shadowE
			a.smoothMain = a.smoothShadow
		} else if a.smoothShadow > 1.6*a.smoothMain && a.smoothMain < 0.75*a.smoothMic {
			// Shadow diverged during double-talk while main stayed accurate.
			a.copyMainToShadow()
		} else if mainE < 0.75*micE {
			// Clear single-talk echo cancellation: refine main filter.
			a.adaptFilter(&a.wMain, a.eMainTime[:], 0.35, avgRefBin)
		}
	}

	// Divergence safety: never output a signal louder than raw mic capture.
	if mainE > 1.05*micE+1e-8 {
		copy(outErr[:dspHopSamples], micHop[:dspHopSamples])
		mainE = micE
		if a.smoothMain > 1.20*a.smoothMic+1e-7 {
			a.dampenFilter(&a.wMain, 0.5)
			a.smoothMain = a.smoothMic
		}
	} else {
		copy(outErr[:dspHopSamples], a.eMainTime[:])
	}

	// 7. Estimate residual echo PSD per bin for unified spectral post-filtering.
	*resEchoPSD = [dspBins]float64{}
	if !farPresent && a.farEndActive < 0.05 {
		return false
	}

	// Compute spectra of valid 160-sample linear echo estimate and residual so
	// overlap-save wrap-around samples cannot bias the residual echo estimator.
	for i := range aecOverlap {
		a.timeScratch[i] = 0
	}
	copy(a.timeScratch[aecOverlap:], a.yMainTime[:])
	a.fft.forward(&a.timeScratch, &a.yValidSpec)

	for i := range aecOverlap {
		a.timeScratch[i] = 0
	}
	copy(a.timeScratch[aecOverlap:], outErr[:dspHopSamples])
	a.fft.forward(&a.timeScratch, &a.eSpec)

	var totalEchoPow, totalErrPow float64
	for k := range dspBins {
		yc := a.yValidSpec[k]
		ec := a.eSpec[k]
		yp := real(yc)*real(yc) + imag(yc)*imag(yc)
		ep := real(ec)*real(ec) + imag(ec)*imag(ec)
		a.echoPowSmooth[k] = 0.70*a.echoPowSmooth[k] + 0.30*yp
		a.errPowSmooth[k] = 0.70*a.errPowSmooth[k] + 0.30*ep
		totalEchoPow += a.echoPowSmooth[k]
		totalErrPow += a.errPowSmooth[k]
	}

	// Estimate coupling between estimated linear echo and remaining residual
	// during far-end single-talk (when linear AEC is actively reducing energy).
	linearReduction := 1.0
	if micE > 1e-8 {
		linearReduction = mainE / micE
	}
	if farPresent && totalEchoPow > 1e-5 && linearReduction < 0.60 {
		instLeak := totalErrPow / (totalEchoPow + 1e-9)
		instLeak = math.Max(0.04, math.Min(0.85, instLeak))
		a.leakFactor = 0.90*a.leakFactor + 0.10*instLeak
	}

	// Double-talk detection: if residual energy significantly exceeds the
	// expected residual echo, near-end speech is active -> back off RES.
	expectedRes := a.leakFactor*totalEchoPow + 1e-6
	doubleTalk := totalErrPow > 2.8*expectedRes && linearReduction > 0.35
	resScale := 1.4
	if doubleTalk {
		// Gentle back-off preserves near-end voice during simultaneous speech.
		ratio := expectedRes / (totalErrPow + 1e-9)
		resScale = math.Max(0.15, math.Min(0.8, 1.5*ratio))
	}

	// Also include a small late-tail floor proportional to far-end spectrum
	// while the filter is still converging (first ~200 ms or path change).
	tailFloor := 0.0
	if totalEchoPow < 0.02*totalRefSpec && farPresent && !doubleTalk {
		tailFloor = 0.015
	}

	// Rescale from overlap-save 160-sample unwindowed FFT energy to match the
	// sqrt-Hann 320-sample STFT energy scale used by nsEnhancer.
	const stftEnergyMatch = 1.0
	for k := range dspBins {
		resEchoPSD[k] = stftEnergyMatch * (resScale*a.leakFactor*a.echoPowSmooth[k] + tailFloor*a.xPow[k]/float64(aecPartitions))
	}

	return farPresent && !doubleTalk && linearReduction < 0.65
}

func (a *aecFilter) adaptFilter(w *[aecPartitions][dspBins]complex128, errTime []float64, mu, avgRefBin float64) {
	for i := range aecOverlap {
		a.timeScratch[i] = 0
	}
	copy(a.timeScratch[aecOverlap:], errTime[:dspHopSamples])
	a.fft.forward(&a.timeScratch, &a.eSpec)

	// Regularization floor prevents boosting silent or near-zero frequency bins.
	// Note that eSpec is non-zero on 160 of 512 samples while xPow sums 512-sample
	// spectra, so mu directly sets the normalized step size without extra 160/512
	// attenuation.
	reg := 0.002*avgRefBin + 1e-6
	step := mu

	for p := range aecPartitions {
		slot := a.head - p
		if slot < 0 {
			slot += aecPartitions
		}
		xP := &a.xRing[slot]
		wP := &w[p]
		for k := range dspBins {
			ek := a.eSpec[k]
			xk := xP[k]
			scale := step / (a.xPow[k] + reg)
			// ek * conj(xk)
			gradR := real(ek)*real(xk) + imag(ek)*imag(xk)
			gradI := imag(ek)*real(xk) - real(ek)*imag(xk)
			wP[k] += complex(gradR*scale, gradI*scale)
		}
	}

	// Time-domain gradient constraint on a rotating subset of partitions per hop
	// keeps every partition strictly causal (length <= 160 samples) with low CPU.
	for range aecConstrainN {
		p := a.constrainIdx
		a.constrainIdx = (a.constrainIdx + 1) % aecPartitions
		a.fft.inverse(&w[p], &a.timeScratch)
		for i := dspHopSamples; i < dspFFTSize; i++ {
			a.timeScratch[i] = 0
		}
		a.fft.forward(&a.timeScratch, &w[p])
	}
}

func (a *aecFilter) recomputeXPow() {
	a.xPow = [dspBins]float64{}
	for p := range aecPartitions {
		xP := &a.xRing[p]
		for k := range dspBins {
			c := xP[k]
			a.xPow[k] += real(c)*real(c) + imag(c)*imag(c)
		}
	}
}

func (a *aecFilter) copyShadowToMain() {
	a.wMain = a.wShadow
}

func (a *aecFilter) copyMainToShadow() {
	a.wShadow = a.wMain
}

func (a *aecFilter) dampenFilter(w *[aecPartitions][dspBins]complex128, factor float64) {
	for p := range aecPartitions {
		for k := range dspBins {
			c := w[p][k]
			w[p][k] = complex(real(c)*factor, imag(c)*factor)
		}
	}
}
