package cache

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// fakeRedis speaks just enough of the Redis protocol for these tests, and can be
// stopped and started again on the same port with its data intact.
type fakeRedis struct {
	t    *testing.T
	addr string

	mu       sync.Mutex
	data     map[string]string
	ttlMs    map[string]int
	readOnly bool
	listener net.Listener
	conns    []net.Conn
}

func startFakeRedis(t *testing.T) *fakeRedis {
	r := &fakeRedis{t: t, addr: "127.0.0.1:0", data: map[string]string{}, ttlMs: map[string]int{}}
	r.start()
	t.Cleanup(r.stop)
	return r
}

func (r *fakeRedis) start() {
	r.t.Helper()
	listener, err := net.Listen("tcp", r.addr)
	if err != nil {
		r.t.Fatalf("fake redis: %v", err)
	}
	r.mu.Lock()
	r.listener, r.addr = listener, listener.Addr().String()
	r.mu.Unlock()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			r.mu.Lock()
			r.conns = append(r.conns, conn)
			r.mu.Unlock()
			go r.serve(conn)
		}
	}()
}

func (r *fakeRedis) stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.listener.Close()
	for _, conn := range r.conns {
		conn.Close()
	}
	r.conns = nil
}

func (r *fakeRedis) port() string {
	_, port, _ := net.SplitHostPort(r.addr)
	return port
}

func (r *fakeRedis) get(key string) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	value, ok := r.data[key]
	return value, ok
}

func (r *fakeRedis) setReadOnly(readOnly bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.readOnly = readOnly
}

func (r *fakeRedis) serve(conn net.Conn) {
	defer conn.Close()
	in := bufio.NewReader(conn)
	for {
		args, err := readCommand(in)
		if err != nil {
			return
		}
		if _, err := io.WriteString(conn, r.reply(args)); err != nil {
			return
		}
	}
}

func readCommand(in *bufio.Reader) ([]string, error) {
	readLength := func() (int, error) {
		line, err := in.ReadString('\n')
		if err != nil {
			return 0, err
		}
		return strconv.Atoi(strings.TrimSpace(line)[1:])
	}
	count, err := readLength()
	if err != nil {
		return nil, err
	}
	args := make([]string, count)
	for i := range args {
		size, err := readLength()
		if err != nil {
			return nil, err
		}
		arg := make([]byte, size+2)
		if _, err := io.ReadFull(in, arg); err != nil {
			return nil, err
		}
		args[i] = string(arg[:size])
	}
	return args, nil
}

func (r *fakeRedis) reply(args []string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch strings.ToUpper(args[0]) {
	case "GET":
		if value, ok := r.data[args[1]]; ok {
			return fmt.Sprintf("$%d\r\n%s\r\n", len(value), value)
		}
		return "$-1\r\n"
	case "SET":
		if r.readOnly {
			return "-READONLY You can't write against a read only replica.\r\n"
		}
		r.data[args[1]] = args[2]
		delete(r.ttlMs, args[1])
		if len(args) == 5 {
			ttl, _ := strconv.Atoi(args[4])
			if strings.EqualFold(args[3], "ex") {
				ttl *= 1000
			}
			r.ttlMs[args[1]] = ttl
		}
		return "+OK\r\n"
	case "DEL", "EXISTS":
		_, ok := r.data[args[1]]
		if strings.EqualFold(args[0], "DEL") {
			delete(r.data, args[1])
		}
		if ok {
			return ":1\r\n"
		}
		return ":0\r\n"
	default: // HELLO and CLIENT are optional
		return "-ERR unknown command\r\n"
	}
}
