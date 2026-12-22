package main

/*
#cgo LDFLAGS: -framework Security
#include <stdlib.h>
int ndTerminalKey(const char *account, unsigned char *key, int create);
int ndCopyLogin(const char *value);
*/
import "C"

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"unsafe"
)

// Only an installation-specific random key lives in the login Keychain.
// Never create a replacement key during a read.
func terminalCipher(create bool) (cipher.AEAD, error) {
	key := make([]byte, 32)
	defer clear(key)
	var allow C.int
	if create {
		allow = 1
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
	}
	account := C.CString(fmt.Sprintf("terminal-%x", sha256.Sum256([]byte(home))))
	defer C.free(unsafe.Pointer(account))
	if C.ndTerminalKey(account, (*C.uchar)(unsafe.Pointer(&key[0])), allow) != 0 {
		return nil, fmt.Errorf("无法访问 macOS 登录钥匙串，请解锁并允许 NetDesk 访问终端密钥")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}
func protectTerminal(data, binding []byte) ([]byte, error) {
	a, err := terminalCipher(true)
	if err != nil {
		return nil, err
	}
	return a.Seal(nil, nil, data, binding), nil
}
func unprotectTerminal(data, binding []byte) ([]byte, error) {
	a, err := terminalCipher(false)
	if err != nil {
		return nil, err
	}
	plain, err := a.Open(nil, nil, data, binding)
	if err != nil {
		return nil, errCredential
	}
	return plain, nil
}
func copyDesktopLogin(value string) error {
	text := C.CString(value)
	defer C.free(unsafe.Pointer(text))
	if C.ndCopyLogin(text) == 0 {
		return fmt.Errorf("无法写入剪贴板，请重试")
	}
	return nil
}
