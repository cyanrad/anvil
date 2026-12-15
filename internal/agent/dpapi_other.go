//go:build !windows

package agent

import "errors"

// dpapiUnprotect is unavailable off Windows; Cursor only stores auth.dpapi on Windows installs.
func dpapiUnprotect(ciphertext []byte) ([]byte, error) {
	return nil, errors.New("dpapi is only available on Windows")
}
