package config

import (
	"fmt"
	"net"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// ValidateExtraListen checks that every address is a TCP host:port, without
// opening it.
func ValidateExtraListen(addrs []string) error {
	for i, addr := range addrs {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return fmt.Errorf("extraListen: %q is not host:port", addr)
		}
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("extraListen: %q needs a port from 1 to 65535", addr)
		}
		if strings.ContainsAny(host, "/ \t\r\n") {
			return fmt.Errorf("extraListen: %q has an invalid host", addr)
		}
		if slices.Contains(addrs[:i], addr) {
			return fmt.Errorf("extraListen: %q is repeated", addr)
		}
	}
	return nil
}

// OnlyLiveOptionsDiffer reports whether next changes only options that apply to
// a running server: extraListen and watchConfig.
func OnlyLiveOptionsDiffer(cur, next Config) bool {
	if slices.Equal(cur.ExtraListen, next.ExtraListen) && cur.WatchConfig == next.WatchConfig {
		return false
	}
	cur.ExtraListen, cur.WatchConfig = next.ExtraListen, next.WatchConfig
	// Runtime state built from Peers, which is compared.
	cur.peerModels = next.peerModels
	return reflect.DeepEqual(cur, next)
}
