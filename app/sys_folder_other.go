//go:build !windows

package main

import "errors"

var errCancelled = errors.New("cancelled")

func pickFolder(owner uintptr, title string) (string, error) {
	return "", errors.New(tr("フォルダ選択はこの OS では未対応です"))
}

func pickFile(owner uintptr, title, filterName, filter string) (string, error) {
	return "", errors.New(tr("ファイル選択はこの OS では未対応です"))
}
