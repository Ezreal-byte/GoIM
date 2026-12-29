//go:build linux || windows

package desktop

import _ "embed"

//go:embed emoji/fallback.ttf
var emojiFallbackFont []byte
