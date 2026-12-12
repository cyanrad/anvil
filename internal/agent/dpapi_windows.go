package agent

import (
	"errors"
	"syscall"
	"unsafe"
)

var (
	modCrypt32              = syscall.NewLazyDLL("crypt32.dll")
	modKernel32             = syscall.NewLazyDLL("kernel32.dll")
	procCryptProtectData    = modCrypt32.NewProc("CryptProtectData")
	procCryptUnprotectData  = modCrypt32.NewProc("CryptUnprotectData")
	procLocalFree           = modKernel32.NewProc("LocalFree")
)

type cryptDataBlob struct {
	cbData uint32
	pbData *byte
}

func bytesToBlob(b []byte) cryptDataBlob {
	if len(b) == 0 {
		return cryptDataBlob{}
	}
	return cryptDataBlob{
		cbData: uint32(len(b)),
		pbData: &b[0],
	}
}

// dpapiUnprotect decrypts a Windows DPAPI (CurrentUser) blob using crypt32.dll without CGo.
func dpapiUnprotect(ciphertext []byte) ([]byte, error) {
	if len(ciphertext) == 0 {
		return nil, errors.New("empty dpapi payload")
	}
	inBlob := bytesToBlob(ciphertext)
	var outBlob cryptDataBlob

	r1, _, err := procCryptUnprotectData.Call(
		uintptr(unsafe.Pointer(&inBlob)),
		0,
		0,
		0,
		0,
		0,
		uintptr(unsafe.Pointer(&outBlob)),
	)
	if r1 == 0 {
		if err != nil && err != syscall.Errno(0) {
			return nil, err
		}
		return nil, errors.New("CryptUnprotectData failed")
	}
	defer func() {
		if outBlob.pbData != nil {
			_, _, _ = procLocalFree.Call(uintptr(unsafe.Pointer(outBlob.pbData)))
		}
	}()

	out := make([]byte, outBlob.cbData)
	copy(out, unsafe.Slice(outBlob.pbData, outBlob.cbData))
	return out, nil
}

// dpapiProtect encrypts plaintext with Windows DPAPI (CurrentUser); used in tests to verify round-trips.
func dpapiProtect(plaintext []byte) ([]byte, error) {
	if len(plaintext) == 0 {
		return nil, errors.New("empty plaintext")
	}
	inBlob := bytesToBlob(plaintext)
	var outBlob cryptDataBlob

	r1, _, err := procCryptProtectData.Call(
		uintptr(unsafe.Pointer(&inBlob)),
		0,
		0,
		0,
		0,
		0,
		uintptr(unsafe.Pointer(&outBlob)),
	)
	if r1 == 0 {
		if err != nil && err != syscall.Errno(0) {
			return nil, err
		}
		return nil, errors.New("CryptProtectData failed")
	}
	defer func() {
		if outBlob.pbData != nil {
			_, _, _ = procLocalFree.Call(uintptr(unsafe.Pointer(outBlob.pbData)))
		}
	}()

	out := make([]byte, outBlob.cbData)
	copy(out, unsafe.Slice(outBlob.pbData, outBlob.cbData))
	return out, nil
}
