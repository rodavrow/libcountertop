//go:build !linux

package dhcp

import (
	"errors"
	"net"
)

func reach(string, net.IP, net.IP) (bool, error) {
	return false, errors.New("dhcp: ARP is only sent on linux")
}
