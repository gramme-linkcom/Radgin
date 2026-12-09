//go:build !windows

package main

import "errors"

var errCancelled = errors.New("cancelled")

func pickFolder(owner uintptr, title string) (string, error) {
	return "", errors.New("フォルダ選択はこの OS では未対応です")
}
