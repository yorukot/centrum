package openvpn

import (
	"bufio"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"sync"
)

// link is the outer connection to the server: one packet per UDP datagram,
// or over TCP, each packet after its 16-bit length.
type link struct {
	conn net.Conn
	tcp  bool
	r    *bufio.Reader
	buf  []byte // reused by read, which one goroutine calls
	wmu  sync.Mutex
}

func newLink(conn net.Conn, network string) *link {
	l := &link{conn: conn, tcp: strings.HasPrefix(network, "tcp"), buf: make([]byte, 65536)}
	if l.tcp {
		l.r = bufio.NewReaderSize(conn, 65536)
	}
	return l
}

// read returns the next packet, valid until the next call.
func (l *link) read() ([]byte, error) {
	if !l.tcp {
		n, err := l.conn.Read(l.buf)
		return l.buf[:n], err
	}
	if _, err := io.ReadFull(l.r, l.buf[:2]); err != nil {
		return nil, err
	}
	n := int(binary.BigEndian.Uint16(l.buf))
	if _, err := io.ReadFull(l.r, l.buf[:n]); err != nil {
		return nil, err
	}
	return l.buf[:n], nil
}

func (l *link) write(p []byte) error {
	if !l.tcp {
		_, err := l.conn.Write(p)
		return err
	}
	b := binary.BigEndian.AppendUint16(make([]byte, 0, 2+len(p)), uint16(len(p)))
	b = append(b, p...)
	l.wmu.Lock()
	defer l.wmu.Unlock()
	_, err := l.conn.Write(b)
	return err
}
