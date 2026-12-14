package worker

import (
	"io"
	"net"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestProcessTree(t *testing.T) {
	switch os.Getenv("SKIM_TREE_TEST") {
	case "leaf":
		c, err := net.Dial("tcp", os.Getenv("SKIM_TREE_ADDR"))
		if err != nil {
			os.Exit(2)
		}
		defer c.Close()
		time.Sleep(30 * time.Second)
		return
	case "parent":
		os.Setenv("SKIM_TREE_TEST", "leaf")
		cmd := exec.Command(os.Args[0], "-test.run=^TestProcessTree$")
		if cmd.Start() != nil {
			os.Exit(3)
		}
		time.Sleep(30 * time.Second)
		return
	}
	ln, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	cmd := exec.Command(os.Args[0], "-test.run=^TestProcessTree$")
	cmd.Env = append(os.Environ(), "SKIM_TREE_TEST=parent", "SKIM_TREE_ADDR="+ln.Addr().String())
	g, err := startGroup(cmd)
	if err != nil {
		t.Fatal(err)
	}
	ln.SetDeadline(time.Now().Add(5 * time.Second))
	c, err := ln.Accept()
	g.terminate(true)
	g.kill()
	cmd.Wait()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(time.Second))
	if _, err = io.ReadFull(c, make([]byte, 1)); err == nil {
		t.Fatal("unexpected payload")
	} else if e, ok := err.(net.Error); ok && e.Timeout() {
		t.Fatal("descendant survived")
	}
}
