package voice

import "math"

const (
	dspFFTSize = 512
	dspHalfFFT = dspFFTSize / 2
	dspBins    = dspHalfFFT + 1
)

// realFFT512 performs zero-allocation 512-point real-to-complex and
// complex-to-real transforms using a 256-point radix-2 complex FFT.
type realFFT512 struct {
	bitRev     [dspHalfFFT]int
	twiddle256 [dspHalfFFT]complex128
	twiddle512 [dspHalfFFT]complex128
	scratch    [dspHalfFFT]complex128
}

func newRealFFT512() realFFT512 {
	var f realFFT512
	for i := range dspHalfFFT {
		r := 0
		v := i
		for range 8 {
			r = (r << 1) | (v & 1)
			v >>= 1
		}
		f.bitRev[i] = r
	}
	offset := 0
	for half := 1; half < dspHalfFFT; half <<= 1 {
		step := -math.Pi / float64(half)
		for j := range half {
			angle := step * float64(j)
			f.twiddle256[offset+j] = complex(math.Cos(angle), math.Sin(angle))
		}
		offset += half
	}
	for k := range dspHalfFFT {
		angle := -2 * math.Pi * float64(k) / float64(dspFFTSize)
		f.twiddle512[k] = complex(math.Cos(angle), math.Sin(angle))
	}
	return f
}

func (f *realFFT512) forward(in *[dspFFTSize]float64, out *[dspBins]complex128) {
	buf := &f.scratch
	for k := range dspHalfFFT {
		buf[k] = complex(in[2*k], in[2*k+1])
	}
	f.fft256(buf, false)

	z0 := buf[0]
	out[0] = complex(real(z0)+imag(z0), 0)
	out[dspHalfFFT] = complex(real(z0)-imag(z0), 0)

	for k := 1; k < dspHalfFFT; k++ {
		a := buf[k]
		b := complex(real(buf[dspHalfFFT-k]), -imag(buf[dspHalfFFT-k]))
		even := complex(0.5*(real(a)+real(b)), 0.5*(imag(a)+imag(b)))
		odd := complex(0.5*(imag(a)-imag(b)), -0.5*(real(a)-real(b)))
		out[k] = even + f.twiddle512[k]*odd
	}
}

func (f *realFFT512) inverse(in *[dspBins]complex128, out *[dspFFTSize]float64) {
	buf := &f.scratch
	buf[0] = complex(0.5*(real(in[0])+real(in[dspHalfFFT])), 0.5*(real(in[0])-real(in[dspHalfFFT])))
	for k := 1; k < dspHalfFFT; k++ {
		a := in[k]
		b := complex(real(in[dspHalfFFT-k]), -imag(in[dspHalfFFT-k]))
		even := complex(0.5*(real(a)+real(b)), 0.5*(imag(a)+imag(b)))
		diff := complex(0.5*(real(a)-real(b)), 0.5*(imag(a)-imag(b)))
		w := f.twiddle512[k]
		wConj := complex(real(w), -imag(w))
		odd := diff * wConj
		buf[k] = even + complex(-imag(odd), real(odd))
	}
	f.fft256(buf, true)
	for k := range dspHalfFFT {
		out[2*k] = real(buf[k])
		out[2*k+1] = imag(buf[k])
	}
}

func (f *realFFT512) fft256(buf *[dspHalfFFT]complex128, inverse bool) {
	for i := range dspHalfFFT {
		j := f.bitRev[i]
		if i < j {
			buf[i], buf[j] = buf[j], buf[i]
		}
	}
	offset := 0
	for half := 1; half < dspHalfFFT; half <<= 1 {
		step := half << 1
		for base := 0; base < dspHalfFFT; base += step {
			for j := range half {
				w := f.twiddle256[offset+j]
				if inverse {
					w = complex(real(w), -imag(w))
				}
				u := buf[base+j]
				v := buf[base+j+half] * w
				buf[base+j] = u + v
				buf[base+j+half] = u - v
			}
		}
		offset += half
	}
	if inverse {
		const invN = 1.0 / float64(dspHalfFFT)
		for i := range dspHalfFFT {
			buf[i] = complex(real(buf[i])*invN, imag(buf[i])*invN)
		}
	}
}
