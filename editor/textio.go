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
	perm := os.FileMode(0o644)
	if fi, err := os.Stat(path); err == nil {
		perm = fi.Mode().Perm()
	}
	tmp := path + ".radgin-tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if err := WriteText(f, s, crlf, bom); err != nil {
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
