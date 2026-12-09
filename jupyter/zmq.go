package jupyter

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

// ---------------------------------------------------------------- ZeroMQ (ZMTP 3.0, NULL security)
//
// Just enough of the ZeroMQ wire protocol to talk to a Jupyter kernel over
// TCP: DEALER sockets for the shell and control channels and a SUB socket
// for iopub. One connection per socket, no reconnection.

type zsock struct {
	c   net.Conn
	r   *bufio.Reader
	wmu sync.Mutex
	ch  string // remote kernels: the channel name (no connection)
}

func zdial(addr, sockType string, timeout time.Duration) (*zsock, error) {
	deadline := time.Now().Add(timeout)
	var c net.Conn
	var err error
	for {
		c, err = net.DialTimeout("tcp", addr, time.Second)
		if err == nil || time.Now().After(deadline) {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if err != nil {
		return nil, err
	}
	z := &zsock{c: c, r: bufio.NewReaderSize(c, 64<<10)}
	c.SetDeadline(time.Now().Add(10 * time.Second))
	if err := z.handshake(sockType); err != nil {
		c.Close()
		return nil, err
	}
	c.SetDeadline(time.Time{})
	return z, nil
}

func (z *zsock) handshake(sockType string) error {
	g := make([]byte, 64)
	g[0], g[9] = 0xff, 0x7f
	g[10], g[11] = 3, 0 // version 3.0
	copy(g[12:32], "NULL")
	if _, err := z.c.Write(g); err != nil {
		return err
	}
	peer := make([]byte, 64)
	if _, err := io.ReadFull(z.r, peer); err != nil {
		return err
	}
	if peer[0] != 0xff || peer[9] != 0x7f || peer[10] < 3 {
		return errors.New("zmq: not a ZMTP 3 peer")
	}
	// READY with our socket type
	var body []byte
	body = append(body, 5)
	body = append(body, "READY"...)
	body = append(body, byte(len("Socket-Type")))
	body = append(body, "Socket-Type"...)
	var l [4]byte
	binary.BigEndian.PutUint32(l[:], uint32(len(sockType)))
	body = append(body, l[:]...)
	body = append(body, sockType...)
	if err := z.writeFrame(body, false, true); err != nil {
		return err
	}
	_, cmd, err := z.readFrame()
	if err != nil {
		return err
	}
	if !cmd {
		return errors.New("zmq: expected READY")
	}
	return nil
}

func (z *zsock) writeFrame(b []byte, more, cmd bool) error {
	var flags byte
	if more {
		flags |= 1
	}
	if cmd {
		flags |= 4
	}
	var hdr []byte
	if len(b) > 255 {
		flags |= 2
		hdr = make([]byte, 9)
		hdr[0] = flags
		binary.BigEndian.PutUint64(hdr[1:], uint64(len(b)))
	} else {
		hdr = []byte{flags, byte(len(b))}
	}
	if _, err := z.c.Write(hdr); err != nil {
		return err
	}
	_, err := z.c.Write(b)
	return err
}

// readFrame returns one frame; more tells whether others follow.
func (z *zsock) readFrame() (b []byte, cmd bool, err error) {
	b, _, cmd, err = z.readFrameMore()
	return
}

func (z *zsock) readFrameMore() (b []byte, more, cmd bool, err error) {
	flags, err := z.r.ReadByte()
	if err != nil {
		return nil, false, false, err
	}
	var n uint64
	if flags&2 != 0 {
		var l [8]byte
		if _, err = io.ReadFull(z.r, l[:]); err != nil {
			return
		}
		n = binary.BigEndian.Uint64(l[:])
	} else {
		c, e := z.r.ReadByte()
		if e != nil {
			return nil, false, false, e
		}
		n = uint64(c)
	}
	if n > 1<<30 {
		return nil, false, false, fmt.Errorf("zmq: frame of %d bytes", n)
	}
	b = make([]byte, n)
	if _, err = io.ReadFull(z.r, b); err != nil {
		return
	}
	return b, flags&1 != 0, flags&4 != 0, nil
}

// Send writes a multipart message.
func (z *zsock) Send(parts [][]byte) error {
	z.wmu.Lock()
	defer z.wmu.Unlock()
	for i, p := range parts {
		if err := z.writeFrame(p, i < len(parts)-1, false); err != nil {
			return err
		}
	}
	return nil
}

// Recv reads a multipart message (commands such as PING are skipped).
func (z *zsock) Recv() ([][]byte, error) {
	var parts [][]byte
	for {
		b, more, cmd, err := z.readFrameMore()
		if err != nil {
			return nil, err
		}
		if cmd {
			continue
		}
		parts = append(parts, b)
		if !more {
			return parts, nil
		}
	}
}

// Subscribe (on a SUB socket) asks for every message: ZMTP 3.0 sends a
// subscription as a message starting with 1.
func (z *zsock) Subscribe(prefix string) error {
	return z.Send([][]byte{append([]byte{1}, prefix...)})
}

func (z *zsock) Close() { z.c.Close() }
