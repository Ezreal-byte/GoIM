//go:build linux || windows || darwin

package desktop

import "github.com/vivaui/viva/app"

// Register the bundled Google Noto Color Emoji fallback font with the platform
// text engine and prepend it to the proportional interface fallback chain so
// GoIM's 79 built-in emojis render identically across Windows, macOS, and Linux
// (including older OS versions missing newer Unicode codepoints like U+1FAE1).
func registerEmojiFallback() func() {
	family, unregister, err := app.RegisterFont(emojiFallbackFont)
	if err != nil {
		return func() {}
	}
	if family != "" {
		app.SetInterfaceFontFallbacks(family)
	}
	return func() {
		app.SetInterfaceFontFallbacks()
		unregister()
	}
}
