package editor

import (
	"bufio"
	"bytes"
	"io"
	"os"
)

// writeText writes a snapshot of a buffer, putting back the file's \r\n
// line ends and BOM. It streams: no copy of the whole text is made.
func WriteText(w io.Writer, s *Snapshot, crlf, bom bool) error {
	bw := bufio.NewWriterSize(w, 64<<10)
	if bom {
		bw.Write([]byte{0xEF, 0xBB, 0xBF})
	}
	var dst io.Writer = bw
	if crlf {
		dst = crlfWriter{bw}
	}
	if _, err := s.WriteTo(dst); err != nil {
		return err
	}
	return bw.Flush()
}

// WriteTextEnc is WriteText through an encoder (nil: UTF-8).
func WriteTextEnc(w io.Writer, s *Snapshot, crlf, bom bool, enc func(io.Writer) io.WriteCloser) error {
	if enc == nil {
		return WriteText(w, s, crlf, bom)
	}
	ew := enc(w)
	if err := WriteText(ew, s, crlf, false); err != nil {
		return err
	}
	return ew.Close()
}

type crlfWriter struct{ w *bufio.Writer }

func (c crlfWriter) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			_, err := c.w.Write(p)
			return n, err
		}
		c.w.Write(p[:i])
		if _, err := c.w.WriteString("\r\n"); err != nil {
			return n, err
		}
		p = p[i+1:]
	}
	return n, nil
}

// saveText writes path through a temporary file next to it, so a failed
// write never leaves the file half written.
func SaveText(path string, s *Snapshot, crlf, bom bool) error {
	return SaveTextEnc(path, s, crlf, bom, nil)
}

// SaveTextEnc is SaveText through an encoder (nil: UTF-8).
func SaveTextEnc(path string, s *Snapshot, crlf, bom bool, enc func(io.Writer) io.WriteCloser) error {
	perm := os.FileMode(0o644)
	if fi, err := os.Stat(path); err == nil {
		perm = fi.Mode().Perm()
	}
	tmp := path + ".radgin-tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if err := WriteTextEnc(f, s, crlf, bom, enc); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
