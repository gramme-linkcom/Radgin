//go:build !windows

package main

import (
	"errors"
	"image"
)

// PDF pages come from Windows.Data.Pdf (sys_pdf_windows.go); elsewhere
// the viewer only says so.

type pdfDoc struct{ sizes []pdfSize }

type pdfSize struct{ W, H float32 }

func openPDF(path string) (*pdfDoc, error) {
	return nil, errors.New(tr("PDF の表示は Windows 10 以降でのみ使えます"))
}

func (d *pdfDoc) render(i, w int, still func() bool) (image.Image, error) {
	return nil, errors.New(tr("PDF の表示は Windows でのみ使えます"))
}

func (d *pdfDoc) close() {}
