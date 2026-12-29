//go:build !linux && !windows && !darwin

package desktop

func registerEmojiFallback() func() { return func() {} }
