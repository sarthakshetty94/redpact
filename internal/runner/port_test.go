package runner

import (
	"net"
	"strconv"
	"testing"
)

func TestFreePortCanBeListenedOn(t *testing.T) {
	p, err := PortChecker{}.FreePort()
	if err != nil || p <= 0 {
		t.Fatalf("port %d, %v", p, err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(p))
	if err != nil {
		t.Fatal(err)
	}
	_ = l.Close()
}
