package network

import (
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

const (
	tcpConnWriteTimeout   = 15 * time.Second
	tcpPacketWriteTimeout = 5 * time.Second
)

// writeTCPPacket serializes and writes a single framed TCP packet with a write deadline.
// When state is provided, state.writeMu guards concurrent writers even on unwrapped net.Conn.
func (st *tcpConnState) writeTCPPacket(conn net.Conn, msgID int32, body []byte) (int, error) {
	if conn == nil {
		return 0, net.ErrClosed
	}
	if st != nil {
		st.writeMu.Lock()
		defer st.writeMu.Unlock()
	}
	if _, isWrapped := conn.(*tcpWriteConn); !isWrapped {
		_ = conn.SetWriteDeadline(time.Now().Add(tcpPacketWriteTimeout))
	}
	bp, buf := acquireWriteBuf(8 + len(body))
	defer releaseWriteBuf(bp)
	pkt := encodeTCPPacketInto(buf, msgID, body)
	n, err := conn.Write(pkt)
	if err == nil && n != len(pkt) {
		err = io.ErrShortWrite
	}
	return n, err
}

func writeTCPPacket(conn net.Conn, state *tcpConnState, msgID int32, body []byte) (int, error) {
	return state.writeTCPPacket(conn, msgID, body)
}

// tcpWriteConn serializes whole-frame writes and permanently fails a connection
// after any ambiguous write outcome. Close deliberately bypasses writeMu so it
// can unblock an in-flight network write.
type tcpWriteConn struct {
	net.Conn

	writeTimeout time.Duration
	writeMu      sync.Mutex
	closed       atomic.Bool
}

func newTCPWriteConn(conn net.Conn, timeout time.Duration) *tcpWriteConn {
	if existing, ok := conn.(*tcpWriteConn); ok {
		return existing
	}
	return &tcpWriteConn{
		Conn:         conn,
		writeTimeout: timeout,
	}
}

func (c *tcpWriteConn) Write(p []byte) (int, error) {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	if c.closed.Load() {
		return 0, net.ErrClosed
	}

	if c.writeTimeout > 0 {
		if err := c.Conn.SetWriteDeadline(time.Now().Add(c.writeTimeout)); err != nil {
			_ = c.Close()
			return 0, fmt.Errorf("set TCP write deadline: %w", err)
		}
	}

	n, err := c.Conn.Write(p)
	if err == nil && n != len(p) {
		err = io.ErrShortWrite
	}
	if err != nil {
		_ = c.Close()
		return n, fmt.Errorf("write TCP frame: %w", err)
	}
	return n, nil
}

func (c *tcpWriteConn) Close() error {
	if !c.closed.CompareAndSwap(false, true) {
		return nil
	}
	return c.Conn.Close()
}
