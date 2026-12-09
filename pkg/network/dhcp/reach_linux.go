//go:build linux

package dhcp

import (
	"errors"
	"fmt"
	"net"
	"time"

	"golang.org/x/sys/unix"
)

const (
	reachCount = 3
	reachWait  = time.Second
)

func reach(iface string, from, to net.IP) (bool, error) {
	link, err := net.InterfaceByName(iface)
	if err != nil {
		return false, fmt.Errorf("dhcp: %s: %w", iface, err)
	}
	frame := arpAsk(link.HardwareAddr, from, to)
	if frame == nil {
		return false, fmt.Errorf("dhcp: cannot ask for %s from %s on %s", to, from, iface)
	}

	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_RAW, int(htons(unix.ETH_P_ARP)))
	if err != nil {
		return false, fmt.Errorf("dhcp: packet socket: %w", err)
	}
	defer unix.Close(fd)

	bind := &unix.SockaddrLinklayer{Protocol: htons(unix.ETH_P_ARP), Ifindex: link.Index}
	if err := unix.Bind(fd, bind); err != nil {
		return false, fmt.Errorf("dhcp: binding to %s: %w", iface, err)
	}

	dest := &unix.SockaddrLinklayer{
		Protocol: htons(unix.ETH_P_ARP),
		Ifindex:  link.Index,
		Halen:    6,
	}
	copy(dest.Addr[:], broadcast)

	for range reachCount {
		if err := unix.Sendto(fd, frame, 0, dest); err != nil {
			return false, fmt.Errorf("dhcp: asking for %s: %w", to, err)
		}
		if heard(fd, link.HardwareAddr, to, reachWait) {
			return true, nil
		}
	}
	return false, nil
}

func heard(fd int, mine net.HardwareAddr, from net.IP, d time.Duration) bool {
	deadline := time.Now().Add(d)
	buf := make([]byte, frameSize)
	for {
		left := time.Until(deadline)
		if left <= 0 {
			return false
		}
		if err := setTimeout(fd, left); err != nil {
			return false
		}
		n, _, err := unix.Recvfrom(fd, buf, 0)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return false
		}
		if answers(buf[:n], mine, from) {
			return true
		}
	}
}
