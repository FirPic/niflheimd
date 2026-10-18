package daemon

import (
	"fmt"
	"net"
	"os"
	"strings"
)

// Notify sends a state such as READY=1, WATCHDOG=1 or STOPPING=1 to systemd
// through $NOTIFY_SOCKET. It does nothing when the variable is unset.
func Notify(state string) error {
	path := os.Getenv("NOTIFY_SOCKET")
	if path == "" {
		return nil
	}
	if strings.HasPrefix(path, "@") {
		path = "\x00" + path[1:]
	}

	conn, err := net.DialUnix("unixgram", nil, &net.UnixAddr{Name: path, Net: "unixgram"})
	if err != nil {
		return fmt.Errorf("connect to notify socket: %w", err)
	}
	defer conn.Close()

	if _, err := conn.Write([]byte(state)); err != nil {
		return fmt.Errorf("write to notify socket: %w", err)
	}
	return nil
}
