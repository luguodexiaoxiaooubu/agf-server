package network

import (
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var netListen = net.Listen

func isBindPermissionError(err error) bool {
	return errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES)
}

func allowLoopbackBindFallback() bool {
	v := strings.TrimSpace(os.Getenv("AGF_ALLOW_LOOPBACK_FALLBACK"))
	return strings.EqualFold(v, "1") || strings.EqualFold(v, "true")
}

func listenAddrWithPermFallback(addr string, allowLoopback bool) (net.Listener, error) {
	ln, err := netListen("tcp", addr)
	if err == nil {
		return ln, nil
	}
	if !isBindPermissionError(err) {
		return nil, err
	}
	ln4, err4 := netListen("tcp4", addr)
	if err4 == nil {
		log.Printf("[NET] WARN listen tcp %s failed (%v); fell back to tcp4 %s", addr, err, ln4.Addr().String())
		return ln4, nil
	}
	if allowLoopback {
		host, portStr, splitErr := net.SplitHostPort(addr)
		if splitErr == nil && portStr != "" && (host == "" || host == "0.0.0.0" || host == "::") {
			loAddr := net.JoinHostPort("127.0.0.1", portStr)
			if lnLo, errLo := netListen("tcp4", loAddr); errLo == nil {
				log.Printf("[NET] WARN listen %s failed (%v / tcp4: %v); fell back to loopback %s", addr, err, err4, lnLo.Addr().String())
				return lnLo, nil
			}
		}
	}
	return nil, err
}

type listenBindResult struct {
	listener       net.Listener
	configuredPort int
	actualPort     int
	fellBack       bool
	primaryErr     error
}

func tcpAddrPort(addr net.Addr) int {
	if addr == nil {
		return 0
	}
	if ta, ok := addr.(*net.TCPAddr); ok {
		return ta.Port
	}
	_, portStr, err := net.SplitHostPort(addr.String())
	if err != nil {
		return 0
	}
	p, err := strconv.Atoi(portStr)
	if err != nil {
		return 0
	}
	return p
}

// listenTCPWithRetryAndFallback binds addr with optional retries on transient
// socket teardown, and if allowFallback is true and primary bind still fails,
// tries fallbackPorts in order on the same host interface.
func listenTCPWithRetryAndFallback(
	addr string,
	allowFallback bool,
	primaryRetries int,
	retryDelay time.Duration,
	fallbackPorts []int,
) (listenBindResult, error) {
	allowLoopback := allowLoopbackBindFallback()
	host, portStr, splitErr := net.SplitHostPort(addr)
	configuredPort := 0
	if splitErr == nil {
		if p, err := strconv.Atoi(portStr); err == nil {
			configuredPort = p
		}
	}

	var primaryErr error
	attempts := 1
	if primaryRetries > 0 {
		attempts += primaryRetries
	}
	for i := 0; i < attempts; i++ {
		if i > 0 && retryDelay > 0 {
			time.Sleep(retryDelay)
		}
		ln, err := listenAddrWithPermFallback(addr, allowLoopback)
		if err == nil {
			actual := tcpAddrPort(ln.Addr())
			if configuredPort <= 0 {
				configuredPort = actual
			}
			return listenBindResult{
				listener:       ln,
				configuredPort: configuredPort,
				actualPort:     actual,
				fellBack:       false,
				primaryErr:     primaryErr,
			}, nil
		}
		if primaryErr == nil {
			primaryErr = err
		}
		if isBindPermissionError(err) {
			break
		}
	}

	if !allowFallback || splitErr != nil || configuredPort == 0 || len(fallbackPorts) == 0 {
		return listenBindResult{configuredPort: configuredPort, primaryErr: primaryErr}, primaryErr
	}

	for _, candPort := range fallbackPorts {
		if candPort <= 0 || candPort > 65535 || candPort == configuredPort {
			continue
		}
		candAddr := net.JoinHostPort(host, strconv.Itoa(candPort))
		ln, err := listenAddrWithPermFallback(candAddr, allowLoopback)
		if err == nil {
			actual := tcpAddrPort(ln.Addr())
			return listenBindResult{
				listener:       ln,
				configuredPort: configuredPort,
				actualPort:     actual,
				fellBack:       true,
				primaryErr:     primaryErr,
			}, nil
		}
	}
	return listenBindResult{
		configuredPort: configuredPort,
		primaryErr:     primaryErr,
	}, fmt.Errorf("%w (fallback ports exhausted)", primaryErr)
}
