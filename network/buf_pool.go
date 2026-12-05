package network

import (
	"bufio"
	"io"
	"sync"
)

const (
	tcpReadBufSize   = 16 * 1024
	tcpReadChunkSize = 64 * 1024

	smallWriteBufCap  = 512
	mediumWriteBufCap = 4 * 1024
	largeWriteBufCap  = 64 * 1024
)

var (
	tcpReaderPool = sync.Pool{
		New: func() any {
			return bufio.NewReaderSize(nil, tcpReadBufSize)
		},
	}

	tcpReadChunkPool = sync.Pool{
		New: func() any {
			b := make([]byte, tcpReadChunkSize)
			return &b
		},
	}

	smallWriteBufPool = sync.Pool{
		New: func() any {
			b := make([]byte, 0, smallWriteBufCap)
			return &b
		},
	}

	mediumWriteBufPool = sync.Pool{
		New: func() any {
			b := make([]byte, 0, mediumWriteBufCap)
			return &b
		},
	}

	largeWriteBufPool = sync.Pool{
		New: func() any {
			b := make([]byte, 0, largeWriteBufCap)
			return &b
		},
	}
)

// acquireTCPReader returns a pooled 16 KiB buffered reader bound to r.
func acquireTCPReader(r io.Reader) *bufio.Reader {
	br := tcpReaderPool.Get().(*bufio.Reader)
	br.Reset(r)
	return br
}

// releaseTCPReader detaches the underlying reader and returns br to the pool.
func releaseTCPReader(br *bufio.Reader) {
	if br == nil {
		return
	}
	br.Reset(nil)
	tcpReaderPool.Put(br)
}

func acquireReadChunkBuf() *[]byte {
	return tcpReadChunkPool.Get().(*[]byte)
}

func releaseReadChunkBuf(bp *[]byte) {
	if bp == nil || cap(*bp) != tcpReadChunkSize {
		return
	}
	*bp = (*bp)[:tcpReadChunkSize]
	tcpReadChunkPool.Put(bp)
}

// acquireWriteBuf returns a pooled byte slice with capacity >= minCap when minCap
// fits within the 64 KiB pool cap. The returned buffer is ONLY valid for synchronous
// write calls that do not retain the slice after Write returns.
func acquireWriteBuf(minCap int) (*[]byte, []byte) {
	if minCap <= 0 {
		minCap = smallWriteBufCap
	}
	switch {
	case minCap <= smallWriteBufCap:
		bp := smallWriteBufPool.Get().(*[]byte)
		return bp, (*bp)[:0]
	case minCap <= mediumWriteBufCap:
		bp := mediumWriteBufPool.Get().(*[]byte)
		return bp, (*bp)[:0]
	case minCap <= largeWriteBufCap:
		bp := largeWriteBufPool.Get().(*[]byte)
		return bp, (*bp)[:0]
	default:
		return nil, make([]byte, 0, minCap)
	}
}

func releaseWriteBuf(bp *[]byte) {
	if bp == nil {
		return
	}
	c := cap(*bp)
	*bp = (*bp)[:0]
	switch c {
	case smallWriteBufCap:
		smallWriteBufPool.Put(bp)
	case mediumWriteBufCap:
		mediumWriteBufPool.Put(bp)
	case largeWriteBufCap:
		largeWriteBufPool.Put(bp)
	}
}
