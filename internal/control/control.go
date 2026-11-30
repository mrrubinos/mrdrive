// Package control is the Unix socket through which `mrdrive trigger`
// asks a running daemon to sync now.
//
// The protocol is one request line per connection, "sync" followed by zero
// or more folder names separated by spaces, and one reply line, "ok" or
// "error <message>".
package control

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	ioTimeout   = 5 * time.Second
	maxLineSize = 4096
)

// ErrAlreadyRunning is returned by [Listen] when another daemon answers on
// the socket.
var ErrAlreadyRunning = errors.New("another mrdrive daemon is running")

// ErrNotRunning is returned by [Trigger] when no daemon listens.
var ErrNotRunning = errors.New("no mrdrive daemon is running")

// Handler syncs the named folders, or every folder when names is empty.
type Handler func(names []string) error

// Server accepts requests on a Unix socket. Create it with [Listen].
type Server struct {
	path     string
	listener *net.UnixListener
}

// Listen creates the socket at path. A stale socket from a crashed daemon
// is replaced.
func Listen(path string) (*Server, error) {
	conn, err := net.DialTimeout("unix", path, ioTimeout)
	if err == nil {
		return nil, errors.Join(ErrAlreadyRunning, conn.Close())
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("remove stale socket: %w", err)
	}
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, fmt.Errorf("listen on %s: %w", path, err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return nil, errors.Join(fmt.Errorf("restrict socket: %w", err), l.Close())
	}
	return &Server{path: path, listener: l}, nil
}

// Close closes a server that never served and deletes its socket file.
func (s *Server) Close() error {
	if err := s.listener.Close(); err != nil {
		return fmt.Errorf("close socket: %w", err)
	}
	return nil
}

// Remove deletes the socket file, for exit paths on which [Server.Serve]
// never returns.
func (s *Server) Remove() error {
	if err := os.Remove(s.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove socket: %w", err)
	}
	return nil
}

// Serve answers requests with handle until ctx is done. It closes the
// socket and waits for open connections before it returns.
func (s *Server) Serve(ctx context.Context, handle Handler) error {
	interrupted := make(chan error, 1)
	stop := context.AfterFunc(ctx, func() {
		interrupted <- s.listener.SetDeadline(time.Now())
	})
	defer stop()

	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		conn, err := s.listener.AcceptUnix()
		if err != nil {
			if ctx.Err() != nil {
				var deadlineErr error
				if !stop() {
					deadlineErr = <-interrupted
				}
				return errors.Join(ctx.Err(), deadlineErr, s.listener.Close())
			}
			return errors.Join(fmt.Errorf("accept: %w", err), s.listener.Close())
		}
		wg.Go(func() { serveConn(conn, handle) })
	}
}

func serveConn(conn *net.UnixConn, handle Handler) {
	reply := answer(conn, handle)
	if _, err := fmt.Fprintln(conn, reply); err != nil {
		fmt.Fprintf(os.Stderr, "control: write reply: %v\n", err)
	}
	if err := conn.Close(); err != nil {
		fmt.Fprintf(os.Stderr, "control: close connection: %v\n", err)
	}
}

func answer(conn *net.UnixConn, handle Handler) string {
	if err := conn.SetDeadline(time.Now().Add(ioTimeout)); err != nil {
		return "error " + err.Error()
	}
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 0, 256), maxLineSize)
	if !scanner.Scan() {
		if err := scanner.Err(); err != nil {
			return "error read request: " + err.Error()
		}
		return "error empty request"
	}
	fields := strings.Fields(scanner.Text())
	if len(fields) == 0 || fields[0] != "sync" {
		return fmt.Sprintf("error unknown request %q", scanner.Text())
	}
	if err := handle(fields[1:]); err != nil {
		return "error " + oneLine(err.Error())
	}
	return "ok"
}

// Trigger asks the daemon listening at path to sync the named folders, or
// every folder when names is empty.
func Trigger(ctx context.Context, path string, names []string) (err error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", path)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNotRunning, err)
	}
	defer func() {
		if closeErr := conn.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	if err := conn.SetDeadline(time.Now().Add(ioTimeout)); err != nil {
		return fmt.Errorf("set deadline: %w", err)
	}
	if _, err := fmt.Fprintln(conn, strings.Join(append([]string{"sync"}, names...), " ")); err != nil {
		return fmt.Errorf("send request: %w", err)
	}
	reply, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		return fmt.Errorf("read reply: %w", err)
	}
	reply = strings.TrimSuffix(reply, "\n")
	if reply == "ok" {
		return nil
	}
	if msg, ok := strings.CutPrefix(reply, "error "); ok {
		return errors.New(msg)
	}
	return fmt.Errorf("unexpected reply %q", reply)
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
