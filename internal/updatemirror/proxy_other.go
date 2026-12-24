//go:build !windows

package updatemirror

import "net/http"

func githubTransport() http.RoundTripper {
	return http.DefaultTransport
}
