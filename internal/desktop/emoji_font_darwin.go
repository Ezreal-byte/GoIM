//go:build darwin

package desktop

import _ "embed"

//go:embed emoji/fallback_sbix.ttf
var emojiFallbackFont []byte
