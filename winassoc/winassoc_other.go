//go:build !windows

// Package winassoc: on other systems there is nothing to register.
package winassoc

import (
	"errors"
	"radgin/i18n"
)

const Software = `Software`

var Exts []string

func Register(software, exe string) error { return errors.New(i18n.T("Windows でのみ使えます")) }
func Remove(software string)              {}
func Registered(software string) bool     { return false }
func OpenDefaultApps()                    {}
